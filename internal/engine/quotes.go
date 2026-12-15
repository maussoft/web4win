package engine

import "strings"

// langQuotes are the quotation marks of languages, from the Unicode
// CLDR: the outer pair, then the inner one.
var langQuotes = map[string][4]string{
	"am": {"«", "»", "‹", "›"}, "ar": {"”", "“", "’", "‘"}, "bg": {"„", "“", "„", "“"},
	"ca": {"«", "»", "“", "”"}, "cs": {"„", "“", "‚", "‘"}, "da": {"“", "”", "‘", "’"},
	"de": {"„", "“", "‚", "‘"}, "el": {"«", "»", "“", "”"}, "es": {"«", "»", "“", "”"},
	"et": {"„", "“", "‚", "‘"}, "fa": {"«", "»", "‹", "›"}, "fi": {"”", "”", "’", "’"},
	"fr": {"«", "»", "«", "»"}, "fr-ch": {"«", "»", "‹", "›"}, "he": {"”", "”", "’", "’"},
	"hr": {"„", "“", "‚", "‘"}, "hu": {"„", "”", "»", "«"}, "is": {"„", "“", "‚", "‘"},
	"it": {"«", "»", "“", "”"}, "ja": {"「", "」", "『", "』"}, "lt": {"„", "“", "„", "“"},
	"lv": {"«", "»", "„", "“"}, "nb": {"«", "»", "‘", "’"}, "nl": {"‘", "’", "‘", "’"},
	"nn": {"«", "»", "‘", "’"}, "no": {"«", "»", "‘", "’"}, "pl": {"„", "”", "«", "»"},
	"pt": {"“", "”", "‘", "’"}, "ro": {"„", "”", "«", "»"}, "ru": {"«", "»", "„", "“"},
	"sk": {"„", "“", "‚", "‘"}, "sl": {"„", "“", "‚", "‘"}, "sr": {"„", "“", "‘", "’"},
	"sv": {"”", "”", "’", "’"}, "uk": {"«", "»", "„", "“"}, "zh-hant": {"「", "」", "『", "』"},
}

// quotesFor returns the quotation marks for content in the language
// lang, those of English when it has none of its own.
func quotesFor(lang string) []string {
	lang = strings.ToLower(lang)
	switch lang {
	case "zh-tw", "zh-hk", "zh-mo":
		lang = "zh-hant"
	}
	for lang != "" {
		if q, ok := langQuotes[lang]; ok {
			return q[:]
		}
		i := strings.LastIndexByte(lang, '-')
		if i < 0 {
			break
		}
		lang = lang[:i]
	}
	return []string{"“", "”", "‘", "’"}
}
