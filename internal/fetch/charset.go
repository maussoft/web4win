package fetch

import (
	"bytes"
	"mime"
	"strings"
	"unicode/utf8"

	"github.com/maussoft/web4win/internal/textenc"
)

// This file finds the encoding of text as browsers do, with the names
// of the Encoding Standard: the byte order mark, the charset of the
// content type and for HTML the <meta> that the prescan of the HTML
// Standard finds.

// bomCharset returns the encoding of a byte order mark at the start of
// data, or "".
func bomCharset(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}):
		return "UTF-8"
	case bytes.HasPrefix(data, []byte{0xfe, 0xff}):
		return "UTF-16BE"
	case bytes.HasPrefix(data, []byte{0xff, 0xfe}):
		return "UTF-16LE"
	}
	return ""
}

// typeCharset returns the encoding of the charset parameter of a
// content type, or "" for none or a label that is not one.
func typeCharset(ct string) string {
	_, params, err := mime.ParseMediaType(ct)
	if err != nil {
		// A parameter that the parser refuses does not hide the charset.
		i := strings.Index(strings.ToLower(ct), "charset=")
		if i < 0 {
			return ""
		}
		v := strings.Trim(strings.TrimSpace(strings.SplitN(ct[i+8:], ";", 2)[0]), `"'`)
		params = map[string]string{"charset": v}
	}
	if name, ok := textenc.Lookup(params["charset"]); ok {
		return name
	}
	return ""
}

// isHTMLType reports whether a content type is HTML, or none.
func isHTMLType(ct string) bool {
	t, _, _ := mime.ParseMediaType(ct)
	t = strings.ToLower(t)
	return t == "" || t == "text/html"
}

// ResourceCharset returns the encoding of a resource that is not a
// document, as scripts and XMLHttpRequest have it: that of a byte order
// mark, else the charset of its content type, else fallback.
func ResourceCharset(data []byte, ct, fallback string) string {
	if cs := bomCharset(data); cs != "" {
		return cs
	}
	if cs := typeCharset(ct); cs != "" {
		return cs
	}
	return fallback
}

// DeclaredCharset returns the encoding that text says it has: by a byte
// order mark, the charset of its content type ct, or for HTML a <meta>
// in its first 1024 bytes; false when it says none.
func DeclaredCharset(data []byte, ct string) (string, bool) {
	if cs := bomCharset(data); cs != "" {
		return cs, true
	}
	if cs := typeCharset(ct); cs != "" {
		return cs, true
	}
	if isHTMLType(ct) {
		if cs := prescan(data[:min(len(data), 1024)]); cs != "" {
			return cs, true
		}
	}
	return "", false
}

// TextCharset returns the encoding of text: what it declares, else
// UTF-8 for text whose start is UTF-8 with other than ASCII, else
// windows-1252.
func TextCharset(data []byte, ct string) string {
	if cs, ok := DeclaredCharset(data, ct); ok {
		return cs
	}
	head := data[:min(len(data), 1024)]
	// A character cut at the end does not count.
	for i := len(head) - 1; i >= 0 && i > len(head)-4; i-- {
		if head[i] < 0x80 {
			break
		}
		if utf8.RuneStart(head[i]) {
			head = head[:i]
			break
		}
	}
	for _, c := range head {
		if c >= 0x80 {
			if utf8.Valid(head) {
				return "UTF-8"
			}
			break
		}
	}
	return "windows-1252"
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\f' || c == '\r'
}

func isLetter(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// prescan is the prescan of a byte stream of the HTML Standard: the
// encoding that a <meta> of the start of a document names, or "".
func prescan(b []byte) string {
	lower := bytes.ToLower(b)
	for pos := 0; pos < len(b); pos++ {
		rest := lower[pos:]
		switch {
		case bytes.HasPrefix(rest, []byte("<!--")):
			end := bytes.Index(lower[pos+2:], []byte("-->"))
			if end < 0 {
				return ""
			}
			pos += 2 + end + 2
		case bytes.HasPrefix(rest, []byte("<meta")) && len(rest) > 5 && (isSpace(rest[5]) || rest[5] == '/'):
			pos += 5
			seen := map[string]bool{}
			gotPragma, needPragma := false, 0 // needPragma: 0 null, 1 false, 2 true
			charset := ""
			for {
				name, value, next, ok := attribute(b, pos)
				pos = next
				if !ok {
					break
				}
				if seen[name] {
					continue
				}
				seen[name] = true
				switch name {
				case "http-equiv":
					if value == "content-type" {
						gotPragma = true
					}
				case "content":
					if cs, ok := charsetFromContent(value); ok && charset == "" {
						charset = cs
						needPragma = 2
					}
				case "charset":
					charset = value
					needPragma = 1
				}
			}
			if needPragma == 0 || needPragma == 2 && !gotPragma {
				pos--
				continue
			}
			name, ok := textenc.Lookup(charset)
			if !ok {
				pos--
				continue
			}
			switch name {
			case "UTF-16BE", "UTF-16LE":
				name = "UTF-8"
			case "x-user-defined":
				name = "windows-1252"
			}
			return name
		case len(rest) > 1 && rest[0] == '<' && (isLetter(rest[1]) || rest[1] == '/' && len(rest) > 2 && isLetter(rest[2])):
			for pos < len(b) && !isSpace(b[pos]) && b[pos] != '>' {
				pos++
			}
			for {
				_, _, next, ok := attribute(b, pos)
				pos = next
				if !ok {
					break
				}
			}
			pos--
		case bytes.HasPrefix(rest, []byte("<!")) || bytes.HasPrefix(rest, []byte("</")) || bytes.HasPrefix(rest, []byte("<?")):
			end := bytes.IndexByte(b[pos:], '>')
			if end < 0 {
				return ""
			}
			pos += end
		}
	}
	return ""
}

// attribute gets an attribute at pos, as the prescan does: its name and
// value in lower case, where the scan goes on, and false when there is
// none.
func attribute(b []byte, pos int) (string, string, int, bool) {
	for pos < len(b) && (isSpace(b[pos]) || b[pos] == '/') {
		pos++
	}
	if pos >= len(b) || b[pos] == '>' {
		return "", "", pos, false
	}
	var name, value []byte
	lower := func(c byte) byte {
		if c >= 'A' && c <= 'Z' {
			return c + 'a' - 'A'
		}
		return c
	}
	for {
		if pos >= len(b) {
			return "", "", pos, false
		}
		c := b[pos]
		if c == '=' && len(name) > 0 {
			pos++
			break
		}
		if isSpace(c) {
			for pos < len(b) && isSpace(b[pos]) {
				pos++
			}
			if pos >= len(b) || b[pos] != '=' {
				return string(name), "", pos, true
			}
			pos++
			break
		}
		if c == '/' || c == '>' {
			return string(name), "", pos, true
		}
		name = append(name, lower(c))
		pos++
	}
	for pos < len(b) && isSpace(b[pos]) {
		pos++
	}
	if pos >= len(b) {
		return "", "", pos, false
	}
	if q := b[pos]; q == '"' || q == '\'' {
		pos++
		for pos < len(b) && b[pos] != q {
			value = append(value, lower(b[pos]))
			pos++
		}
		if pos >= len(b) {
			return "", "", pos, false
		}
		return string(name), string(value), pos + 1, true
	}
	if b[pos] == '>' {
		return string(name), "", pos, true
	}
	for pos < len(b) && !isSpace(b[pos]) && b[pos] != '>' {
		value = append(value, lower(b[pos]))
		pos++
	}
	if pos >= len(b) {
		return "", "", pos, false
	}
	return string(name), string(value), pos, true
}

// charsetFromContent extracts the encoding from the content attribute of
// a <meta>, as the HTML Standard does.
func charsetFromContent(s string) (string, bool) {
	ls := strings.ToLower(s)
	pos := 0
	for {
		i := strings.Index(ls[pos:], "charset")
		if i < 0 {
			return "", false
		}
		pos += i + 7
		for pos < len(s) && isSpace(s[pos]) {
			pos++
		}
		if pos < len(s) && s[pos] == '=' {
			pos++
			break
		}
	}
	for pos < len(s) && isSpace(s[pos]) {
		pos++
	}
	if pos >= len(s) {
		return "", false
	}
	if q := s[pos]; q == '"' || q == '\'' {
		end := strings.IndexByte(s[pos+1:], q)
		if end < 0 {
			return "", false
		}
		return s[pos+1 : pos+1+end], true
	}
	end := pos
	for end < len(s) && !isSpace(s[end]) && s[end] != ';' {
		end++
	}
	return s[pos:end], true
}
