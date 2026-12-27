package css

import (
	"strings"

	tcss "github.com/tdewolff/parse/v2/css"
)

// SerializeMediaList returns the media queries of a media query list as
// the CSS Object Model serializes them: in lower case but for the values,
// with "all and" left out and an invalid query as "not all". An empty
// list has none.
func SerializeMediaList(text string) []string {
	toks := trimSpace(tokenize(text))
	if len(toks) == 0 {
		return nil
	}
	var out []string
	start := 0
	for i := 0; i <= len(toks); {
		if i == len(toks) || toks[i].TokenType == tcss.CommaToken {
			q, ok := serializeMediaQuery(trimSpace(toks[start:i]))
			if !ok {
				q = "not all"
			}
			out = append(out, q)
			start = i + 1
			i++
			continue
		}
		i = skipToks(toks, i, len(toks))
	}
	return out
}

// SerializeMediaQuery returns a single media query as SerializeMediaList
// does; ok is false when text is not one valid query.
func SerializeMediaQuery(text string) (string, bool) {
	toks := trimSpace(tokenize(text))
	for i := 0; i < len(toks); i = skipToks(toks, i, len(toks)) {
		if toks[i].TokenType == tcss.CommaToken {
			return "", false
		}
	}
	return serializeMediaQuery(toks)
}

// mediaWords returns the components of a query: idents and blocks, white
// space left out.
func mediaWords(toks []tcss.Token) [][]tcss.Token {
	var out [][]tcss.Token
	for i := 0; i < len(toks); {
		if toks[i].TokenType == tcss.WhitespaceToken {
			i++
			continue
		}
		j := skipToks(toks, i, len(toks))
		out = append(out, toks[i:j])
		i = j
	}
	return out
}

func wordIs(w []tcss.Token, kw string) bool { return len(w) == 1 && isKeyword(w[0], kw) }

func serializeMediaQuery(toks []tcss.Token) (string, bool) {
	words := mediaWords(toks)
	if len(words) == 0 {
		return "", false
	}
	// [not | only]? <media-type> [and <condition-without-or>]?
	k := 0
	mod := ""
	if wordIs(words[0], "not") || wordIs(words[0], "only") {
		if len(words) > 1 && len(words[1]) == 1 && words[1][0].TokenType == tcss.IdentToken {
			mod = strings.ToLower(string(words[0][0].Data))
			k = 1
		}
	}
	if len(words[k]) == 1 && words[k][0].TokenType == tcss.IdentToken {
		mt := strings.ToLower(Unescape(string(words[k][0].Data)))
		switch mt {
		case "not", "only", "and", "or", "layer":
			return "", false
		}
		k++
		cond := ""
		if k < len(words) {
			if !wordIs(words[k], "and") || k+1 >= len(words) {
				return "", false
			}
			c, ok := serializeMediaCondition(words[k+1:], false)
			if !ok {
				return "", false
			}
			cond = c
		}
		s := SerializeIdent(mt)
		if mod != "" {
			s = mod + " " + s
		}
		if cond != "" {
			if mod == "" && mt == "all" {
				return cond, true
			}
			s += " and " + cond
		}
		return s, true
	}
	return serializeMediaCondition(words, true)
}

// serializeMediaCondition serializes a media condition: not, or parts in
// parentheses joined by "and" or, with or, by "or".
func serializeMediaCondition(words [][]tcss.Token, or bool) (string, bool) {
	if len(words) == 0 {
		return "", false
	}
	if wordIs(words[0], "not") {
		if len(words) != 2 {
			return "", false
		}
		s, ok := serializeMediaInParens(words[1])
		return "not " + s, ok
	}
	var parts []string
	joiner := ""
	for i, w := range words {
		if i%2 == 1 {
			var j string
			switch {
			case wordIs(w, "and"):
				j = "and"
			case wordIs(w, "or") && or:
				j = "or"
			default:
				return "", false
			}
			if joiner != "" && joiner != j {
				return "", false
			}
			joiner = j
			continue
		}
		s, ok := serializeMediaInParens(w)
		if !ok {
			return "", false
		}
		parts = append(parts, s)
	}
	if len(words)%2 == 0 {
		return "", false
	}
	return strings.Join(parts, " "+joiner+" "), true
}

// mediaFeatures are the media features that queries may test, without
// their min- and max- forms.
var mediaFeatures = map[string]bool{
	"width": true, "height": true, "aspect-ratio": true, "orientation": true, "device-width": true, "device-height": true,
	"device-aspect-ratio": true, "resolution": true, "scan": true, "grid": true, "update": true, "overflow-block": true,
	"overflow-inline": true, "color": true, "color-index": true, "monochrome": true, "color-gamut": true, "dynamic-range": true,
	"video-dynamic-range": true, "pointer": true, "hover": true, "any-pointer": true, "any-hover": true, "inverted-colors": true,
	"prefers-color-scheme": true, "prefers-contrast": true, "prefers-reduced-motion": true, "prefers-reduced-transparency": true,
	"prefers-reduced-data": true, "forced-colors": true, "scripting": true, "display-mode": true, "-webkit-device-pixel-ratio": true,
	"device-posture": true, "-webkit-transform-3d": true, "environment-blending": true,
}

func knownMediaFeature(name string) bool {
	if mediaFeatures[name] {
		return true
	}
	if n, ok := strings.CutPrefix(name, "min-"); ok {
		return mediaFeatures[n]
	}
	if n, ok := strings.CutPrefix(name, "max-"); ok {
		return mediaFeatures[n]
	}
	if n, ok := strings.CutPrefix(name, "-webkit-min-"); ok {
		return n == "device-pixel-ratio"
	}
	if n, ok := strings.CutPrefix(name, "-webkit-max-"); ok {
		return n == "device-pixel-ratio"
	}
	return false
}

// serializeMediaInParens serializes a condition or feature in parentheses.
func serializeMediaInParens(w []tcss.Token) (string, bool) {
	if w[0].TokenType == tcss.FunctionToken && w[len(w)-1].TokenType == tcss.RightParenthesisToken {
		// <general-enclosed>: valid, and false.
		return normalizeTokens(w), true
	}
	if w[0].TokenType != tcss.LeftParenthesisToken || w[len(w)-1].TokenType != tcss.RightParenthesisToken {
		return "", false
	}
	s, ok := serializeMediaFeature(w)
	if !ok {
		inner := trimSpace(w[1 : len(w)-1])
		if len(inner) == 0 {
			return "", false
		}
		if inner[0].TokenType == tcss.IdentToken && knownMediaFeature(strings.ToLower(Unescape(string(inner[0].Data)))) {
			return "", false
		}
		return "(" + normalizeTokens(inner) + ")", true
	}
	return s, true
}

// serializeMediaFeature serializes a media feature or a condition in
// parentheses.
func serializeMediaFeature(w []tcss.Token) (string, bool) {
	inner := trimSpace(w[1 : len(w)-1])
	words := mediaWords(inner)
	if len(words) == 0 {
		return "", false
	}
	if len(words[0]) > 1 || wordIs(words[0], "not") {
		// A condition in parentheses.
		if s, ok := serializeMediaCondition(words, true); ok {
			return "(" + s + ")", true
		}
		if len(words) == 1 {
			return "", false
		}
	}
	// A feature: (name), (name: value) or a range.
	if len(inner) >= 1 && inner[0].TokenType == tcss.IdentToken {
		name := strings.ToLower(Unescape(string(inner[0].Data)))
		rest := trimSpace(inner[1:])
		if len(rest) == 0 {
			if !knownMediaFeature(name) || strings.HasPrefix(name, "min-") || strings.HasPrefix(name, "max-") {
				return "", false
			}
			return "(" + name + ")", true
		}
		if rest[0].TokenType == tcss.ColonToken {
			v := trimSpace(rest[1:])
			if len(v) == 0 || !knownMediaFeature(name) {
				return "", false
			}
			return "(" + name + ": " + normalizeTokens(v) + ")", true
		}
	}
	// A range: value op name, name op value or value op name op value.
	var parts []string
	var cur []tcss.Token
	names := 0
	flush := func() bool {
		c := trimSpace(cur)
		cur = nil
		if len(c) == 0 {
			return false
		}
		if len(c) == 1 && c[0].TokenType == tcss.IdentToken {
			name := strings.ToLower(Unescape(string(c[0].Data)))
			if knownMediaFeature(name) {
				names++
				parts = append(parts, name)
				return true
			}
		}
		parts = append(parts, normalizeTokens(c))
		return true
	}
	ops := 0
	for k := 0; k < len(inner); k++ {
		t := inner[k]
		if t.TokenType == tcss.DelimToken && (string(t.Data) == "<" || string(t.Data) == ">" || string(t.Data) == "=") {
			if !flush() {
				return "", false
			}
			op := string(t.Data)
			if op != "=" && k+1 < len(inner) && inner[k+1].TokenType == tcss.DelimToken && string(inner[k+1].Data) == "=" {
				op += "="
				k++
			}
			parts = append(parts, op)
			ops++
			continue
		}
		cur = append(cur, t)
	}
	if !flush() || ops == 0 || ops > 2 || names != 1 {
		return "", false
	}
	return "(" + strings.Join(parts, " ") + ")", true
}
