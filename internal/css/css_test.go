package css

import (
	"strconv"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	sh := Parse(`
@import url("a.css") screen;
@import 'b.css';
h1, .x > p, ul  li a { color: red; margin: 0 auto !important }
@media (max-width: 600px) { p { color: blue } }
@font-face { font-family: x; src: url(x.woff) }
@keyframes k { from { color: red } to { color: blue } }
div { --gap: 4px; width: calc(100% - 2 * var(--gap)) }
bad { color: ; } ok { color: green }
`)
	if len(sh.Imports) != 2 || sh.Imports[0].URL != "a.css" || sh.Imports[0].Media != "screen" || sh.Imports[1].URL != "b.css" {
		t.Fatalf("imports: %+v", sh.Imports)
	}
	var sels []string
	for _, r := range sh.Rules {
		sels = append(sels, r.Selector+"|"+r.Media)
	}
	want := []string{"h1|", ".x > p|", "ul li a|", "p|(max-width: 600px)", "div|", "bad|", "ok|"}
	if len(sels) != len(want) {
		t.Fatalf("rules: %q", sels)
	}
	for i := range want {
		if sels[i] != want[i] {
			t.Fatalf("rule %d: %q, want %q", i, sels[i], want[i])
		}
	}
	d := sh.Rules[0].Decls
	if len(d) != 2 || d[1].Prop != "margin" || d[1].Value != "0 auto" || !d[1].Important {
		t.Fatalf("decls: %+v", d)
	}
	if v := sh.Rules[4].Decls; len(v) != 2 || v[0].Prop != "--gap" || v[1].Value != "calc(100% - 2 * var(--gap))" {
		t.Fatalf("custom: %+v", v)
	}
	if v := sh.Rules[6].Decls; len(v) != 1 || v[0].Value != "green" {
		t.Fatalf("recovery: %+v", v)
	}
}

func TestContainer(t *testing.T) {
	// The rules in @container and @scope are there, with the media
	// around them and the conditions of the @container rules; those in
	// @scope are relative to the scoping root.
	sh := Parse(`@container(min-width:460px){.a{color:red}@media print{.b{color:blue}}}
@media screen{@container card (width > 1px){.c{color:green}@container style(--x: 1){.f{color:red}}}}@scope (.x){.d{color:navy}}.e{color:gray}
@container none (width > 1px){.g{color:red}}`)
	var got []string
	for _, r := range sh.Rules {
		got = append(got, r.Selector+"|"+r.Media+"|"+strconv.Itoa(len(r.Container)))
	}
	want := ".a||1|.b|print|1|.c|screen|1|.f|screen|2|:where(:scope) .d||0|.e||0"
	if strings.Join(got, "|") != want {
		t.Fatalf("%q", got)
	}
	if c := sh.Rules[2].Container[0][0]; c.Name != "card" || c.Axes != 1 {
		t.Fatalf("%+v", c)
	}
}

func TestContainerQuery(t *testing.T) {
	vars := func(name string) (string, bool) {
		if name == "--a" {
			return " b  c ", true
		}
		return "", false
	}
	env := ContainerEnv{Width: 200, Height: 100, Var: vars}
	for _, c := range []struct {
		prelude   string
		ok, match bool
		axes      uint8
	}{
		{"(min-width: 150px)", true, true, 1},
		{"(width < 150px), (height = 100px)", true, true, 3},
		{"card (inline-size > 100px) and (block-size < 50px)", true, false, 12},
		{"not (width > 300px)", true, true, 1},
		{"(aspect-ratio > 1 / 1)", true, true, 3},
		{"(orientation: landscape)", true, true, 3},
		{"style(--a: b c)", true, true, 0},
		{"style(not (--a: b))", true, true, 0},
		{"style(--x)", true, false, 0},
		{"--name", true, true, 0},
		{"(unknown: 1)", true, false, 0},
		{"none (width > 1px)", false, false, 0},
		{"(width > 1px) and", false, false, 0},
	} {
		conds, ok := ParseContainer(c.prelude)
		if ok != c.ok {
			t.Errorf("%q: ok %v", c.prelude, ok)
			continue
		}
		if !ok {
			continue
		}
		match := false
		var axes uint8
		for _, cond := range conds {
			match = match || cond.Match(env)
			axes |= cond.Axes
		}
		if match != c.match || axes != c.axes {
			t.Errorf("%q: match %v, axes %d", c.prelude, match, axes)
		}
	}
}

func TestParseGarbage(t *testing.T) {
	for _, s := range []string{"", "{", "}", "a{", "@media{", "@container{", "@container x{.a{", "@scope", "a{b", `a{content:"`, "<!-- a{} -->", "@import", "a{;;;}", "a{b:url(", "a{b:url(x y", `a{b:url(x\`, `a{b:url("x" y`} {
		Parse(s)
		ParseInline(s)
	}
}

// TestBadURL checks that a bad url token ends where its URL does, as in
// CSS 2.1: the rest is tokenized as usual and a ")" closes it.
func TestBadURL(t *testing.T) {
	for _, c := range []struct {
		css  string
		want string // the selectors of the rules with declarations
	}{
		{"#a { b: url(foo\"bar\") } #b { c: d }", "#b"},
		{"#a { b: url(foo\"bar) }\n#b { c: d }", ""},
		{"#a { b: url(foo\"bar) }\n) }\n#b { c: d }", "#b"},
		{"#a { b: url(() }\n#b { c: d }", ""},
		{"#a { b: url(}{\"\"{)}); c: d }", "#a"},
		{"#a { b: url( { x ); c: d }", "#a"},
		{"#a { b: url(a b); c: d }", "#a"},
	} {
		var sels []string
		for _, r := range Parse(c.css).Rules {
			for _, d := range r.Decls {
				if d.Prop == "b" {
					t.Errorf("%q: bad url kept", c.css)
				}
			}
			if len(r.Decls) > 0 {
				sels = append(sels, r.Selector)
			}
		}
		if got := strings.Join(sels, ","); got != c.want {
			t.Errorf("%q: rules %q, want %q", c.css, got, c.want)
		}
	}
}

func TestInline(t *testing.T) {
	d := ParseInline("color: red; background:url(a.png) no-repeat ;FONT-SIZE:12px")
	if len(d) != 3 || d[2].Prop != "font-size" || d[1].Value != "url(a.png) no-repeat" {
		t.Fatalf("%+v", d)
	}
}

// TestInlineRuleLike checks that a rule-like part of a style attribute is
// a bad declaration that runs to the next ";", as css-style-attr and the
// parsing of a list of declarations in CSS Syntax 3 say.
func TestInlineRuleLike(t *testing.T) {
	for s, want := range map[string]string{
		"color: red; a {} color: green":                       "color:red",
		"color: red; a {} color: green; b: c":                 "color:red b:c",
		"x: lime; {x: red; x: red; } x: red; color: green;":   "x:lime color:green",
		"@unsupported { splines: reticulating } color: green": "color:green",
	} {
		var got []string
		for _, d := range ParseInline(s) {
			got = append(got, d.Prop+":"+d.Value)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%q: %q, want %q", s, got, want)
		}
	}
}

func TestLength(t *testing.T) {
	u := Units{Em: 10, Rem: 16, VW: 1000, VH: 500}
	for _, c := range []struct {
		in       string
		px, pct  float64
		auto, ok bool
	}{
		{"10px", 10, 0, false, true},
		{"2em", 20, 0, false, true},
		{"1.5rem", 24, 0, false, true},
		{"50%", 0, 50, false, true},
		{"auto", 0, 0, true, true},
		{"12pt", 16, 0, false, true},
		{"10vw", 100, 0, false, true},
		{"calc(100% - 20px)", -20, 100, false, true},
		{"calc(2 * 3px + 1em)", 16, 0, false, true},
		{"calc((100% - 10px) / 2)", -5, 50, false, true},
		{"-1e1px", -10, 0, false, true},
		{"10", 0, 0, false, false},
		{"red", 0, 0, false, false},
		{"max(10px, 2em)", 20, 0, false, true},
		{"clamp(10%, 50%, 20%)", 0, 20, false, true},
		{"calc(round(up, 11px, 5px) + abs(-1em))", 25, 0, false, true},
		{"calc(5)", 0, 0, false, false},
		{"min(0, 100%)", 0, 0, false, false},
		{"calc(1px + 1deg)", 0, 0, false, false},
		{"calc(cos(0deg) * 10px)", 10, 0, false, true},
		{"calc(tan(0turn) * 10px + 1px)", 1, 0, false, true},
	} {
		l, ok := ParseLength(c.in, u)
		if ok != c.ok || ok && (l.Px != c.px || l.Pct != c.pct || l.Auto != c.auto) {
			t.Errorf("%s: %+v %v", c.in, l, ok)
		}
	}
	// Not linear in the base: resolved when the base is known.
	l, ok := ParseLength("min(100px, 50%)", u)
	if !ok || l.Resolve(100) != 50 || l.Resolve(1000) != 100 {
		t.Errorf("min(100px, 50%%): %+v %v", l, ok)
	}
	for in, want := range map[string]float64{"calc(3 / 2)": 1.5, "sign(-2)": -1, "calc(pi)": 3.141592653589793} {
		if n, ok := Number(in); !ok || n != want {
			t.Errorf("%s: %v %v", in, n, ok)
		}
	}
	if n, ok := Integer("calc(3 / 2)"); !ok || n != 2 {
		t.Errorf("calc(3 / 2) as an integer: %v %v", n, ok)
	}
}

func TestColor(t *testing.T) {
	for in, want := range map[string]Color{
		"red":                                {255, 0, 0, 255},
		"#0f0":                               {0, 255, 0, 255},
		"#11223344":                          {0x11, 0x22, 0x33, 0x44},
		"rgb(1, 2, 3)":                       {1, 2, 3, 255},
		"rgba(255,0,0,0.5)":                  {255, 0, 0, 128},
		"rgb(100% 0% 0% / 50%)":              {255, 0, 0, 128},
		"hsl(120, 100%, 50%)":                {0, 255, 0, 255},
		"hsl(240deg 100% 50%)":               {0, 0, 255, 255},
		"transparent":                        {},
		"RebeccaPurple":                      {0x66, 0x33, 0x99, 255},
		"light-dark(#f3f3f2, rgb(30,30,30))": {0xf3, 0xf3, 0xf2, 255},
		"lab(46.2775% -47.5621 48.5837)":     {0, 128, 0, 255},
		"oklch(51.975% 0.17686 142.495)":     {0, 128, 0, 255},
		"color(display-p3 0.21604 0.49418 0.13151)": {0, 128, 0, 255},
		"hwb(120 0% 49.8039%)":                      {0, 128, 0, 255},
		"rgb(from green r g calc(b + 255))":         {0, 128, 255, 255},
		"color-mix(in srgb, red, blue)":             {128, 0, 128, 255},
		"rgb(calc(255 / 2) 0 0 / none)":             {128, 0, 0, 0},
		"ThreeDFace":                                {0xef, 0xef, 0xef, 255},
	} {
		c, _, ok := ParseColor(in)
		if !ok || c != want {
			t.Errorf("%s: %v %v", in, c, ok)
		}
	}
	for _, bad := range []string{"nonsense", "hsl(0, 255, 128)", "rgb(1, 2%, 3)", "rgb(from red r g b, 1)", "lab(1 2)"} {
		if _, _, ok := ParseColor(bad); ok {
			t.Errorf("%s parsed", bad)
		}
	}
	if c, cur, ok := ParseColor("color-mix(in srgb, currentColor, white)"); !ok || !cur {
		t.Errorf("color-mix with currentColor: %v %v", c, ok)
	}
}

func TestFields(t *testing.T) {
	got := Fields(`url(a b.png) no-repeat, "x y" rgb(1, 2, 3) 1px/2px`)
	want := []string{"url(a b.png)", "no-repeat", ",", `"x y"`, "rgb(1, 2, 3)", "1px", "/", "2px"}
	if len(got) != len(want) {
		t.Fatalf("%q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%q", got)
		}
	}
	// Minified: functions without white space between them.
	got = Fields(`clamp(1px,2vw,3px)max(5vw,18px)minmax(0,calc(1fr))`)
	want = []string{"clamp(1px,2vw,3px)", "max(5vw,18px)", "minmax(0,calc(1fr))"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("%q", got)
	}
}

func TestMedia(t *testing.T) {
	env := MediaEnv{Width: 800, Height: 600}
	for q, want := range map[string]bool{
		"":                              true,
		"screen":                        true,
		"print":                         false,
		"screen and (min-width: 700px)": true,
		"screen and (max-width: 700px)": false,
		"print, (max-width: 1000px)":    true,
		"not print":                     true,
		"(min-width: 40em)":             true,
		"(width >= 600px)":              true,
		"(400px <= width <= 700px)":     false,
		"(prefers-color-scheme: dark)":  false,
		"only screen and (orientation:landscape)": true,
		"not all":                          false,
		"unknown":                          false,
		"not unknown":                      true,
		"(unknown)":                        false,
		"not (unknown)":                    false,
		"(unknown) or (color)":             true,
		"not ((unknown) and (color))":      false,
		"(color) and (color) or (color)":   false,
		"(orientation: sideways)":          false,
		"not (orientation: sideways)":      false,
		"screen and (min-width: 10%)":      false,
		"only (color)":                     false,
		"screen and":                       false,
		"(aspect-ratio: 4/3)":              true,
		"(width = 800px)":                  true,
		"(800px > width)":                  false,
		"screen, ":                         true,
		"all;(max-width: 700px)":           false,
		"print, screen;(min-width: 700px)": true,
	} {
		if got := MatchMedia(q, env); got != want {
			t.Errorf("%q: %v", q, got)
		}
	}
}

func TestPrintMedia(t *testing.T) {
	env := MediaEnv{Width: 700, Height: 1000, Print: true}
	for q, want := range map[string]bool{
		"print":                        true,
		"screen":                       false,
		"all":                          true,
		"not screen":                   true,
		"print and (max-width: 800px)": true,
		"screen, print":                true,
	} {
		if got := MatchMedia(q, env); got != want {
			t.Errorf("%q: got %v, want %v", q, got, want)
		}
	}
}

func TestParsedMedia(t *testing.T) {
	sh := Parse(`@media screen and (min-width:100px) and (max-width : 200px){a{color:red}} @media only screen and (max-width:50px){b{x:y}}`)
	if len(sh.Rules) != 2 {
		t.Fatalf("%+v", sh.Rules)
	}
	if !MatchMedia(sh.Rules[0].Media, MediaEnv{Width: 150}) || MatchMedia(sh.Rules[0].Media, MediaEnv{Width: 250}) {
		t.Errorf("media %q", sh.Rules[0].Media)
	}
	if MatchMedia(sh.Rules[1].Media, MediaEnv{Width: 150}) {
		t.Errorf("media %q", sh.Rules[1].Media)
	}
}

func TestBangMakesDeclarationInvalid(t *testing.T) {
	s := Parse(`a { border: 5em solid red ! error; color: red !important; --x: a!b; --y: (a!b) }`)
	got := s.Rules[0].Decls
	if len(got) != 2 || got[0].Prop != "color" || !got[0].Important || got[1].Prop != "--y" {
		t.Errorf("got %+v", got)
	}
}

func TestPreprocess(t *testing.T) {
	// A \ before CR LF continues a string; CR and FF end a line; NUL is
	// U+FFFD, a letter, so that gr\0een is one identifier.
	s := Parse("a { content: \"x\\\r\ny\"; color: gr\x00een }\rb\f{ color: green }")
	if len(s.Rules) != 2 || s.Rules[1].Selector != "b" {
		t.Fatalf("%+v", s.Rules)
	}
	d := s.Rules[0].Decls
	if len(d) != 2 || Unquote(d[0].Value) != "xy" || d[1].Value != "gr\uFFFDeen" {
		t.Errorf("%+v", d)
	}
}

func TestAttrNamespace(t *testing.T) {
	// The prefix of an attribute in attr() is the sheet's: its URI takes
	// its place. One that is not declared stays.
	s := Parse(`@namespace x url(http://example.com/x); a { content: attr(x|one) attr( x|two, "") attr(y|three) attr(|four) }`)
	want := `attr("http://example.com/x"|one) attr( "http://example.com/x"|two, "") attr(y|three) attr(|four)`
	if d := s.Rules[0].Decls; len(d) != 1 || d[0].Value != want {
		t.Errorf("%+v", d)
	}
}

func TestEscapedAtKeyword(t *testing.T) {
	// The name of an at-rule may be escaped, as any identifier.
	s := Parse(`@\69 mport "x.css"; @\6d edia print { a { color: red } }`)
	if len(s.Imports) != 1 || len(s.Rules) != 1 || s.Rules[0].Media != "print" {
		t.Errorf("%+v %+v", s.Imports, s.Rules)
	}
}

func TestImportConditions(t *testing.T) {
	// A layer and a supports() condition may come before the media.
	defer func(f func(string, string) bool) { SupportsDecl = f }(SupportsDecl)
	SupportsDecl = func(prop, v string) bool { return prop == "display" && v == "block" }
	s := Parse(`@import url(a.css) layer; @import "b.css" LAYER(x.y) supports(display: block) screen;
@import "c.css" supports(not (display: block)); @import "d.css" layer(x) print;`)
	var got []string
	for _, im := range s.Imports {
		got = append(got, im.URL+":"+im.Media)
	}
	if strings.Join(got, " ") != "a.css: b.css:screen d.css:print" {
		t.Errorf("%q", got)
	}
}

func TestSupportsGrammar(t *testing.T) {
	defer func(f func(string, string) bool, g func(string, map[string]string) bool) {
		SupportsDecl, SupportsSelector = f, g
	}(SupportsDecl, SupportsSelector)
	SupportsDecl = func(prop, v string) bool { return prop == "color" && v == "red" }
	SupportsSelector = func(sel string, _ map[string]string) bool { return sel == "a > b" }
	for cond, want := range map[string]bool{
		"(color: red)":                   true,
		"(COLOR : red !important)":       true,
		"(color: blue)":                  false,
		"(foo: bar)":                     false,
		"(--x: anything [ { } ])":        true,
		"(--x:)":                         true,
		"(color:)":                       false,
		"(color: red; color: red)":       false,
		"not (color: blue)":              true,
		"not (color: red)":               false,
		"NOT (foo: bar)":                 true,
		"not(color: blue)":               false,
		"(color: red) and (color: red)":  true,
		"(color: red) and (color: blue)": false,
		"(color: blue) or (color: red)":  true,
		"(color: red) and (color: red) or (color: red)":    false,
		"(color: red) and ((color: blue) or (color: red))": true,
		"((color: red))":                    true,
		"(not (color: blue))":               true,
		"(color: red) and(color: red)":      false,
		"(color: red)and (color: red)":      false,
		"color: red":                        false,
		"":                                  false,
		"foo(color: red)":                   false,
		"not foo(color: red)":               true,
		"(foo bar baz)":                     false,
		"not (foo bar baz)":                 true,
		"(color: red) or (foo bar)":         true,
		"selector(a > b)":                   true,
		"selector(a >)":                     false,
		"not selector(a >)":                 true,
		"(color: red) (color: red)":         false,
		"not (color: red) and (color: red)": false,
	} {
		if got := Supports(cond); got != want {
			t.Errorf("Supports(%q) = %v, want %v", cond, got, want)
		}
	}
}

func TestVarSyntax(t *testing.T) {
	s := Parse(`a { --a: var(--b,!); --b: var(--c,;); --c: red); color: VAR(--d, (!)); --e: var(--f, x) }`)
	got := s.Rules[0].Decls
	if len(got) != 2 || got[0].Prop != "color" || got[0].Value != "var(--d, (!))" || got[1].Prop != "--e" {
		t.Errorf("got %+v", got)
	}
}

func TestMediaValues(t *testing.T) {
	env := MediaEnv{Width: 800, Height: 600}
	for q, want := range map[string]bool{
		"(max-aspect-ratio: 0/0)":                    true,
		"(min-aspect-ratio: calc(59/79))":            true,
		"(aspect-ratio > calc(2 * 1) / calc(3 * 1))": true,
		"(resolution >= calc(2x - 96dpi))":           true,
		"(resolution <= calc(sign(50%) * 1dpi))":     false,
		"(resolution >= calc(sign(50%) * 1dpi))":     false,
		"(min-color: -10)":                           true,
		"(not (max-monochrome: -10))":                true,
		"(MIN-WIDTH: 0CM)":                           true,
		"(heİght)":                                   false,
	} {
		if got := MatchMedia(q, env); got != want {
			t.Errorf("%s: %v, want %v", q, got, want)
		}
	}
}

func TestCustomMedia(t *testing.T) {
	sh := Parse(`@custom-media --narrow (max-width: 200px), print; @custom-media --yes true; @custom-media --loop (--loop); @custom-media bad (color);`)
	env := MediaEnv{Width: 150, Custom: map[string]string{}}
	for _, c := range sh.CustomMedia {
		env.Custom[c.Name] = c.Query
	}
	if len(sh.CustomMedia) != 3 {
		t.Fatalf("%+v", sh.CustomMedia)
	}
	for q, want := range map[string]bool{
		"(--narrow)":            true,
		"not (--narrow)":        false,
		"(--yes) and (color)":   true,
		"(--loop)":              false,
		"(--undefined)":         false,
		"screen and (--narrow)": true,
	} {
		if got := MatchMedia(q, env); got != want {
			t.Errorf("%q: got %v, want %v", q, got, want)
		}
	}
	env.Width = 300
	if MatchMedia("(--narrow)", env) {
		t.Errorf("(--narrow) at 300px")
	}
}
