// Package weburl parses and serializes URLs as the URL Standard of the
// WHATWG says browsers do (https://url.spec.whatwg.org/): the basic URL
// parser with its state overrides for the setters of the URL API, hosts
// with IPv4, IPv6 and international domain names, the origin, and the
// application/x-www-form-urlencoded format of URLSearchParams.
package weburl

import (
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/maussoft/web4win/internal/textenc"
)

// ErrInvalid is returned for input that is not a URL.
var ErrInvalid = errors.New("invalid URL")

// A URL is a parsed URL. Host and Port are serialized; a URL without a
// host has HasHost false, and Port is -1 when the URL has none.
type URL struct {
	Scheme   string
	Username string
	Password string
	Host     string
	HasHost  bool
	Port     int
	Path     []string // the segments, unless the path is opaque
	Opaque   string   // the opaque path of a URL like mailto:x
	IsOpaque bool
	Query    string
	HasQuery bool
	Fragment string
	HasFrag  bool
}

// Parse parses input, relative to base when base is not nil.
func Parse(input string, base *URL) (*URL, error) {
	return ParseEncoding(input, base, nil)
}

// ParseEncoding parses input as Parse does, with the query encoded by
// enc, a function that encodes a string in the encoding of a document;
// nil stands for UTF-8.
func ParseEncoding(input string, base *URL, enc textenc.Encoder) (*URL, error) {
	u := &URL{Port: -1}
	if !u.parse(input, base, stateNone, enc) {
		return nil, ErrInvalid
	}
	return u, nil
}

// ParseRef parses ref relative to the URL base, as a string; it returns
// the serialized URL, or "" and false for a ref that is not a URL.
func ParseRef(ref, base string) (string, bool) {
	var b *URL
	if base != "" {
		var err error
		if b, err = Parse(base, nil); err != nil {
			return "", false
		}
	}
	u, err := Parse(ref, b)
	if err != nil {
		return "", false
	}
	return u.String(), true
}

type state int

const (
	stateNone state = iota
	stateSchemeStart
	stateScheme
	stateNoScheme
	stateSpecialRelativeOrAuthority
	statePathOrAuthority
	stateRelative
	stateRelativeSlash
	stateSpecialAuthoritySlashes
	stateSpecialAuthorityIgnoreSlashes
	stateAuthority
	stateHost
	stateHostname
	statePort
	stateFile
	stateFileSlash
	stateFileHost
	statePathStart
	statePath
	stateOpaquePath
	stateQuery
	stateFragment
)

// specialPorts are the special schemes and their default ports.
var specialPorts = map[string]int{"ftp": 21, "file": -1, "http": 80, "https": 443, "ws": 80, "wss": 443}

// IsSpecial reports whether the scheme is a special one.
func IsSpecial(scheme string) bool {
	_, ok := specialPorts[scheme]
	return ok
}

// DefaultPort returns the default port of a scheme, or -1.
func DefaultPort(scheme string) int {
	if p, ok := specialPorts[scheme]; ok {
		return p
	}
	return -1
}

// Special reports whether the scheme of u is a special one.
func (u *URL) Special() bool { return IsSpecial(u.Scheme) }

func (u *URL) credentials() bool { return u.Username != "" || u.Password != "" }

// cannotHaveCredentials reports whether u cannot have a username,
// password or port.
func (u *URL) cannotHaveCredentials() bool {
	return !u.HasHost || u.Host == "" || u.Scheme == "file"
}

func isAlpha(c rune) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func isDigit(c rune) bool { return c >= '0' && c <= '9' }
func isHex(c rune) bool {
	return isDigit(c) || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func lower(c rune) rune {
	if c >= 'A' && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}

// isWindowsDriveLetter reports whether s is two code points, an ASCII
// letter and a colon or (unless normalized) a bar.
func isWindowsDriveLetter(s []rune, normalized bool) bool {
	return len(s) == 2 && isAlpha(s[0]) && (s[1] == ':' || !normalized && s[1] == '|')
}

// startsWithWindowsDriveLetter is the check of the URL Standard.
func startsWithWindowsDriveLetter(s []rune) bool {
	if len(s) < 2 || !isWindowsDriveLetter(s[:2], false) {
		return false
	}
	if len(s) == 2 {
		return true
	}
	switch s[2] {
	case '/', '\\', '?', '#':
		return true
	}
	return false
}

func isSingleDot(s string) bool {
	return s == "." || strings.EqualFold(s, "%2e")
}

func isDoubleDot(s string) bool {
	switch strings.ToLower(s) {
	case "..", ".%2e", "%2e.", "%2e%2e":
		return true
	}
	return false
}

func (u *URL) shortenPath() {
	if u.Scheme == "file" && len(u.Path) == 1 && isWindowsDriveLetter([]rune(u.Path[0]), true) {
		return
	}
	if len(u.Path) > 0 {
		u.Path = u.Path[:len(u.Path)-1]
	}
}

// trimC0Space removes the C0 controls and spaces at both ends.
func trimC0Space(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return r <= 0x20 })
}

// removeTabNewline removes ASCII tabs and newlines.
func removeTabNewline(s string) string {
	if !strings.ContainsAny(s, "\t\n\r") {
		return s
	}
	return strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, s)
}

// parse is the basic URL parser of the URL Standard, on u, with a state
// override unless override is stateNone. It reports whether it did not
// fail.
func (u *URL) parse(input string, base *URL, override state, enc textenc.Encoder) bool {
	if override == stateNone {
		input = trimC0Space(input)
	}
	in := []rune(removeTabNewline(input))
	st := override
	if st == stateNone {
		st = stateSchemeStart
	}
	var buf []rune
	atSign, insideBrackets, passwordToken := false, false, false
	const eof = -1
	for p := 0; p <= len(in); p++ {
		c := rune(eof)
		if p < len(in) {
			c = in[p]
		}
		rest := in[min(p+1, len(in)):]
		switch st {
		case stateSchemeStart:
			if isAlpha(c) {
				buf = append(buf, lower(c))
				st = stateScheme
			} else if override == stateNone {
				st = stateNoScheme
				p--
			} else {
				return false
			}
		case stateScheme:
			if isAlpha(c) || isDigit(c) || c == '+' || c == '-' || c == '.' {
				buf = append(buf, lower(c))
			} else if c == ':' {
				scheme := string(buf)
				if override != stateNone {
					if u.Special() != IsSpecial(scheme) {
						return true
					}
					if (u.credentials() || u.Port >= 0) && scheme == "file" {
						return true
					}
					if u.Scheme == "file" && u.HasHost && u.Host == "" {
						return true
					}
				}
				u.Scheme = scheme
				if override != stateNone {
					if u.Port == DefaultPort(u.Scheme) {
						u.Port = -1
					}
					return true
				}
				buf = buf[:0]
				switch {
				case u.Scheme == "file":
					st = stateFile
				case u.Special() && base != nil && base.Scheme == u.Scheme:
					st = stateSpecialRelativeOrAuthority
				case u.Special():
					st = stateSpecialAuthoritySlashes
				case len(rest) > 0 && rest[0] == '/':
					st = statePathOrAuthority
					p++
				default:
					u.IsOpaque, u.Opaque = true, ""
					st = stateOpaquePath
				}
			} else if override == stateNone {
				buf = buf[:0]
				st = stateNoScheme
				p = -1
			} else {
				return false
			}
		case stateNoScheme:
			if base == nil || base.IsOpaque && c != '#' {
				return false
			} else if base.IsOpaque && c == '#' {
				u.Scheme = base.Scheme
				u.IsOpaque, u.Opaque = true, base.Opaque
				u.Query, u.HasQuery = base.Query, base.HasQuery
				u.Fragment, u.HasFrag = "", true
				st = stateFragment
			} else if base.Scheme != "file" {
				st = stateRelative
				p--
			} else {
				st = stateFile
				p--
			}
		case stateSpecialRelativeOrAuthority:
			if c == '/' && len(rest) > 0 && rest[0] == '/' {
				st = stateSpecialAuthorityIgnoreSlashes
				p++
			} else {
				st = stateRelative
				p--
			}
		case statePathOrAuthority:
			if c == '/' {
				st = stateAuthority
			} else {
				st = statePath
				p--
			}
		case stateRelative:
			u.Scheme = base.Scheme
			if c == '/' || u.Special() && c == '\\' {
				st = stateRelativeSlash
			} else {
				u.Username, u.Password = base.Username, base.Password
				u.Host, u.HasHost, u.Port = base.Host, base.HasHost, base.Port
				u.Path = append([]string(nil), base.Path...)
				u.Query, u.HasQuery = base.Query, base.HasQuery
				if c == '?' {
					u.Query, u.HasQuery = "", true
					st = stateQuery
				} else if c == '#' {
					u.Fragment, u.HasFrag = "", true
					st = stateFragment
				} else if c != eof {
					u.Query, u.HasQuery = "", false
					u.shortenPath()
					st = statePath
					p--
				}
			}
		case stateRelativeSlash:
			if u.Special() && (c == '/' || c == '\\') {
				st = stateSpecialAuthorityIgnoreSlashes
			} else if c == '/' {
				st = stateAuthority
			} else {
				u.Username, u.Password = base.Username, base.Password
				u.Host, u.HasHost, u.Port = base.Host, base.HasHost, base.Port
				st = statePath
				p--
			}
		case stateSpecialAuthoritySlashes:
			if c == '/' && len(rest) > 0 && rest[0] == '/' {
				st = stateSpecialAuthorityIgnoreSlashes
				p++
			} else {
				st = stateSpecialAuthorityIgnoreSlashes
				p--
			}
		case stateSpecialAuthorityIgnoreSlashes:
			if c != '/' && c != '\\' {
				st = stateAuthority
				p--
			}
		case stateAuthority:
			if c == '@' {
				if atSign {
					buf = append([]rune("%40"), buf...)
				}
				atSign = true
				for _, r := range buf {
					if r == ':' && !passwordToken {
						passwordToken = true
						continue
					}
					e := percentEncodeRune(r, userinfoSet)
					if passwordToken {
						u.Password += e
					} else {
						u.Username += e
					}
				}
				buf = buf[:0]
			} else if c == eof || c == '/' || c == '?' || c == '#' || u.Special() && c == '\\' {
				if atSign && len(buf) == 0 {
					return false
				}
				p -= len(buf) + 1
				buf = buf[:0]
				st = stateHost
			} else {
				buf = append(buf, c)
			}
		case stateHost, stateHostname:
			if override != stateNone && u.Scheme == "file" {
				p--
				st = stateFileHost
			} else if c == ':' && !insideBrackets {
				if len(buf) == 0 {
					return false
				}
				if override == stateHostname {
					return false
				}
				h, ok := parseHost(string(buf), !u.Special())
				if !ok {
					return false
				}
				u.Host, u.HasHost = h, true
				buf = buf[:0]
				st = statePort
			} else if c == eof || c == '/' || c == '?' || c == '#' || u.Special() && c == '\\' {
				p--
				if u.Special() && len(buf) == 0 {
					return false
				} else if override != stateNone && len(buf) == 0 && (u.credentials() || u.Port >= 0) {
					return false
				}
				h, ok := parseHost(string(buf), !u.Special())
				if !ok {
					return false
				}
				u.Host, u.HasHost = h, true
				buf = buf[:0]
				st = statePathStart
				if override != stateNone {
					return true
				}
			} else {
				if c == '[' {
					insideBrackets = true
				} else if c == ']' {
					insideBrackets = false
				}
				buf = append(buf, c)
			}
		case statePort:
			if isDigit(c) {
				buf = append(buf, c)
			} else if c == eof || c == '/' || c == '?' || c == '#' || u.Special() && c == '\\' || override != stateNone {
				if len(buf) != 0 {
					port := 0
					for _, d := range buf {
						port = port*10 + int(d-'0')
						if port > 65535 {
							return false
						}
					}
					if port == DefaultPort(u.Scheme) {
						u.Port = -1
					} else {
						u.Port = port
					}
					buf = buf[:0]
					if override != stateNone {
						return true
					}
				}
				if override != stateNone {
					return false
				}
				st = statePathStart
				p--
			} else {
				return false
			}
		case stateFile:
			u.Scheme = "file"
			u.Host, u.HasHost = "", true
			if c == '/' || c == '\\' {
				st = stateFileSlash
			} else if base != nil && base.Scheme == "file" {
				u.Host, u.HasHost = base.Host, base.HasHost
				u.Path = append([]string(nil), base.Path...)
				u.Query, u.HasQuery = base.Query, base.HasQuery
				if c == '?' {
					u.Query, u.HasQuery = "", true
					st = stateQuery
				} else if c == '#' {
					u.Fragment, u.HasFrag = "", true
					st = stateFragment
				} else if c != eof {
					u.Query, u.HasQuery = "", false
					if !startsWithWindowsDriveLetter(in[p:]) {
						u.shortenPath()
					} else {
						u.Path = nil
					}
					st = statePath
					p--
				}
			} else {
				st = statePath
				p--
			}
		case stateFileSlash:
			if c == '/' || c == '\\' {
				st = stateFileHost
			} else {
				if base != nil && base.Scheme == "file" {
					u.Host, u.HasHost = base.Host, base.HasHost
					if !startsWithWindowsDriveLetter(in[min(p, len(in)):]) && len(base.Path) > 0 && isWindowsDriveLetter([]rune(base.Path[0]), true) {
						u.Path = append(u.Path, base.Path[0])
					}
				}
				st = statePath
				p--
			}
		case stateFileHost:
			if c == eof || c == '/' || c == '\\' || c == '?' || c == '#' {
				p--
				if override == stateNone && isWindowsDriveLetter(buf, false) {
					st = statePath
				} else if len(buf) == 0 {
					u.Host, u.HasHost = "", true
					if override != stateNone {
						return true
					}
					st = statePathStart
				} else {
					h, ok := parseHost(string(buf), !u.Special())
					if !ok {
						return false
					}
					if h == "localhost" {
						h = ""
					}
					u.Host, u.HasHost = h, true
					if override != stateNone {
						return true
					}
					buf = buf[:0]
					st = statePathStart
				}
			} else {
				buf = append(buf, c)
			}
		case statePathStart:
			if u.Special() {
				st = statePath
				if c != '/' && c != '\\' {
					p--
				}
			} else if override == stateNone && c == '?' {
				u.Query, u.HasQuery = "", true
				st = stateQuery
			} else if override == stateNone && c == '#' {
				u.Fragment, u.HasFrag = "", true
				st = stateFragment
			} else if c != eof {
				st = statePath
				if c != '/' {
					p--
				}
			} else if override != stateNone && !u.HasHost {
				u.Path = append(u.Path, "")
			}
		case statePath:
			slash := c == '/' || u.Special() && c == '\\'
			if c == eof || slash || override == stateNone && (c == '?' || c == '#') {
				seg := string(buf)
				if isDoubleDot(seg) {
					u.shortenPath()
					if !slash {
						u.Path = append(u.Path, "")
					}
				} else if isSingleDot(seg) && !slash {
					u.Path = append(u.Path, "")
				} else if !isSingleDot(seg) {
					if u.Scheme == "file" && len(u.Path) == 0 && isWindowsDriveLetter(buf, false) {
						seg = string(buf[0]) + ":"
					}
					u.Path = append(u.Path, seg)
				}
				buf = buf[:0]
				if c == '?' {
					u.Query, u.HasQuery = "", true
					st = stateQuery
				} else if c == '#' {
					u.Fragment, u.HasFrag = "", true
					st = stateFragment
				}
			} else {
				buf = append(buf, []rune(percentEncodeRune(c, pathSet))...)
			}
		case stateOpaquePath:
			if c == '#' {
				u.Fragment, u.HasFrag = "", true
				st = stateFragment
			} else if c == '?' {
				u.Query, u.HasQuery = "", true
				st = stateQuery
			} else if c == ' ' {
				if len(rest) > 0 && (rest[0] == '?' || rest[0] == '#') {
					u.Opaque += "%20"
				} else {
					u.Opaque += " "
				}
			} else if c != eof {
				u.Opaque += percentEncodeRune(c, c0ControlSet)
			}
		case stateQuery:
			if enc != nil && (!u.Special() || u.Scheme == "ws" || u.Scheme == "wss") {
				enc = nil
			}
			if override == stateNone && c == '#' || c == eof {
				set := querySet
				if u.Special() {
					set = specialQuerySet
				}
				u.Query += percentEncodeString(string(buf), set, enc)
				buf = buf[:0]
				if c == '#' {
					u.Fragment, u.HasFrag = "", true
					st = stateFragment
				}
			} else {
				buf = append(buf, c)
			}
		case stateFragment:
			if c != eof {
				u.Fragment += percentEncodeRune(c, fragmentSet)
			}
		}
	}
	return true
}

// String serializes u.
func (u *URL) String() string {
	var b strings.Builder
	b.WriteString(u.Scheme)
	b.WriteByte(':')
	if u.HasHost {
		b.WriteString("//")
		if u.credentials() {
			b.WriteString(u.Username)
			if u.Password != "" {
				b.WriteByte(':')
				b.WriteString(u.Password)
			}
			b.WriteByte('@')
		}
		b.WriteString(u.Host)
		if u.Port >= 0 {
			b.WriteByte(':')
			b.WriteString(strconv.Itoa(u.Port))
		}
	} else if !u.IsOpaque && len(u.Path) > 1 && u.Path[0] == "" {
		b.WriteString("/.")
	}
	b.WriteString(u.Pathname())
	if u.HasQuery {
		b.WriteByte('?')
		b.WriteString(u.Query)
	}
	if u.HasFrag {
		b.WriteByte('#')
		b.WriteString(u.Fragment)
	}
	return b.String()
}

// Pathname returns the serialized path.
func (u *URL) Pathname() string {
	if u.IsOpaque {
		return u.Opaque
	}
	var b strings.Builder
	for _, s := range u.Path {
		b.WriteByte('/')
		b.WriteString(s)
	}
	return b.String()
}

// HostPort returns the host and port, as the host getter of the URL API.
func (u *URL) HostPort() string {
	if !u.HasHost {
		return ""
	}
	if u.Port < 0 {
		return u.Host
	}
	return u.Host + ":" + strconv.Itoa(u.Port)
}

// PortString returns the port, or "".
func (u *URL) PortString() string {
	if u.Port < 0 {
		return ""
	}
	return strconv.Itoa(u.Port)
}

// Search returns the query with its "?", or "" when it is empty.
func (u *URL) Search() string {
	if !u.HasQuery || u.Query == "" {
		return ""
	}
	return "?" + u.Query
}

// Hash returns the fragment with its "#", or "" when it is empty.
func (u *URL) Hash() string {
	if !u.HasFrag || u.Fragment == "" {
		return ""
	}
	return "#" + u.Fragment
}

// Origin returns the serialized origin of u, "null" for an opaque one.
func (u *URL) Origin() string {
	switch u.Scheme {
	case "blob":
		p, err := Parse(u.Pathname(), nil)
		if err == nil && (p.Scheme == "http" || p.Scheme == "https") {
			return p.Origin()
		}
		return "null"
	case "ftp", "http", "https", "ws", "wss":
		s := u.Scheme + "://" + u.Host
		if u.Port >= 0 {
			s += ":" + strconv.Itoa(u.Port)
		}
		return s
	}
	return "null"
}

// stripTrailingSpaces removes the spaces at the end of an opaque path
// when the URL has neither query nor fragment.
func (u *URL) stripTrailingSpaces() {
	if !u.IsOpaque || u.HasFrag || u.HasQuery {
		return
	}
	u.Opaque = strings.TrimRight(u.Opaque, " ")
}

// Set changes a part of u as the setter of the URL API by that name
// does: protocol, username, password, host, hostname, port, pathname,
// search or hash. Values that do not fit leave u as it was.
func (u *URL) Set(name, v string) {
	switch name {
	case "protocol":
		u.parse(v+":", nil, stateSchemeStart, nil)
	case "username":
		if !u.cannotHaveCredentials() {
			u.Username = percentEncodeString(v, userinfoSet, nil)
		}
	case "password":
		if !u.cannotHaveCredentials() {
			u.Password = percentEncodeString(v, userinfoSet, nil)
		}
	case "host", "hostname":
		if u.IsOpaque {
			return
		}
		st := stateHost
		if name == "hostname" {
			st = stateHostname
		}
		u.parse(v, nil, st, nil)
	case "port":
		if u.cannotHaveCredentials() {
			return
		}
		if v == "" {
			u.Port = -1
			return
		}
		u.parse(v, nil, statePort, nil)
	case "pathname":
		if u.IsOpaque {
			return
		}
		u.Path = nil
		u.parse(v, nil, statePathStart, nil)
	case "search":
		if v == "" {
			u.Query, u.HasQuery = "", false
			u.stripTrailingSpaces()
			return
		}
		v = strings.TrimPrefix(v, "?")
		u.Query, u.HasQuery = "", true
		u.parse(v, nil, stateQuery, nil)
	case "hash":
		if v == "" {
			u.Fragment, u.HasFrag = "", false
			u.stripTrailingSpaces()
			return
		}
		v = strings.TrimPrefix(v, "#")
		u.Fragment, u.HasFrag = "", true
		u.parse(v, nil, stateFragment, nil)
	case "query":
		// The update steps of URLSearchParams: v is serialized already.
		u.Query, u.HasQuery = v, v != ""
		if v == "" {
			u.stripTrailingSpaces()
		}
	}
}

// Percent-encode sets, as functions of a code point.
type encodeSet func(c rune) bool

func c0ControlSet(c rune) bool { return c < 0x20 || c > 0x7e }

func fragmentSet(c rune) bool {
	return c0ControlSet(c) || c == ' ' || c == '"' || c == '<' || c == '>' || c == '`'
}

func querySet(c rune) bool {
	return c0ControlSet(c) || c == ' ' || c == '"' || c == '#' || c == '<' || c == '>'
}

func specialQuerySet(c rune) bool { return querySet(c) || c == '\'' }

func pathSet(c rune) bool {
	return querySet(c) || c == '?' || c == '^' || c == '`' || c == '{' || c == '}'
}

func userinfoSet(c rune) bool {
	return pathSet(c) || c == '/' || c == ':' || c == ';' || c == '=' || c == '@' || c >= '[' && c <= ']' || c == '|'
}

func componentSet(c rune) bool {
	return userinfoSet(c) || c >= '$' && c <= '&' || c == '+' || c == ','
}

func formSet(c rune) bool {
	return componentSet(c) || c == '!' || c >= '\'' && c <= ')' || c == '~'
}

const upperHex = "0123456789ABCDEF"

func appendPercent(b []byte, c byte) []byte {
	return append(b, '%', upperHex[c>>4], upperHex[c&15])
}

// percentEncodeRune is the UTF-8 percent-encoding of a code point.
func percentEncodeRune(c rune, set encodeSet) string {
	if !set(c) {
		return string(c)
	}
	var tmp [utf8.UTFMax]byte
	n := utf8.EncodeRune(tmp[:], c)
	var b []byte
	for _, x := range tmp[:n] {
		b = appendPercent(b, x)
	}
	return string(b)
}

// percentEncodeString percent-encodes s, in the encoding enc (UTF-8 when
// nil).
func percentEncodeString(s string, set encodeSet, enc textenc.Encoder) string {
	if enc == nil {
		var b strings.Builder
		for _, c := range s {
			b.WriteString(percentEncodeRune(c, set))
		}
		return b.String()
	}
	var b []byte
	enc(s, func(p []byte) {
		for _, x := range p {
			// The set is asked about the byte as a code point.
			if x < 0x80 && !set(rune(x)) {
				b = append(b, x)
			} else {
				b = appendPercent(b, x)
			}
		}
	}, func(r rune) {
		b = append(b, "%26%23"+strconv.Itoa(int(r))+"%3B"...)
	})
	return string(b)
}

// PercentEncode percent-encodes s, encoded by enc (UTF-8 when nil), with
// the set by name: c0, fragment, query, special-query, path, userinfo,
// component or form.
func PercentEncode(s, set string, enc textenc.Encoder) string {
	sets := map[string]encodeSet{"c0": c0ControlSet, "fragment": fragmentSet, "query": querySet, "special-query": specialQuerySet,
		"path": pathSet, "userinfo": userinfoSet, "component": componentSet, "form": formSet}
	return percentEncodeString(s, sets[set], enc)
}

// percentDecode decodes the percent-encoded bytes of s.
func percentDecode(s string) []byte {
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) && isHex(rune(s[i+1])) && isHex(rune(s[i+2])) {
			v, _ := strconv.ParseUint(s[i+1:i+3], 16, 8)
			b = append(b, byte(v))
			i += 2
			continue
		}
		b = append(b, s[i])
	}
	return b
}

// ParseForm parses application/x-www-form-urlencoded input into its
// name-value pairs.
func ParseForm(s string) [][2]string {
	var out [][2]string
	for part := range strings.SplitSeq(s, "&") {
		if part == "" {
			continue
		}
		name, value, _ := strings.Cut(part, "=")
		name = strings.ReplaceAll(name, "+", " ")
		value = strings.ReplaceAll(value, "+", " ")
		out = append(out, [2]string{textenc.DecodeUTF8(percentDecode(name), false), textenc.DecodeUTF8(percentDecode(value), false)})
	}
	return out
}

// SerializeForm serializes name-value pairs as
// application/x-www-form-urlencoded, encoded by enc (UTF-8 when nil).
func SerializeForm(pairs [][2]string, enc textenc.Encoder) string {
	var b strings.Builder
	ser := func(s string) {
		e := percentEncodeString(s, func(c rune) bool { return c != ' ' && formSet(c) }, enc)
		b.WriteString(strings.ReplaceAll(e, " ", "+"))
	}
	for i, p := range pairs {
		if i > 0 {
			b.WriteByte('&')
		}
		ser(p[0])
		b.WriteByte('=')
		ser(p[1])
	}
	return b.String()
}

// PercentDecode percent-decodes s and decodes the bytes as UTF-8.
func PercentDecode(s string) string {
	return textenc.DecodeUTF8(percentDecode(s), false)
}
