package weburl

import (
	"math/big"
	"strconv"
	"strings"

	"golang.org/x/net/idna"

	"github.com/maussoft/web4win/internal/textenc"
)

// parseHost is the host parser of the URL Standard; it returns the
// serialized host.
func parseHost(input string, notSpecial bool) (string, bool) {
	if strings.HasPrefix(input, "[") {
		if !strings.HasSuffix(input, "]") {
			return "", false
		}
		a, ok := parseIPv6([]rune(input[1 : len(input)-1]))
		if !ok {
			return "", false
		}
		return "[" + serializeIPv6(a) + "]", true
	}
	if notSpecial {
		return parseOpaqueHost(input)
	}
	domain := textenc.DecodeUTF8(percentDecode(input), false)
	ascii, ok := DomainToASCII(domain, false)
	if !ok {
		return "", false
	}
	if strings.ContainsFunc(ascii, isForbiddenDomain) {
		return "", false
	}
	if endsInNumber(ascii) {
		v, ok := parseIPv4(ascii)
		if !ok {
			return "", false
		}
		return serializeIPv4(v), true
	}
	return ascii, true
}

func isForbiddenHost(c rune) bool {
	switch c {
	case 0, '\t', '\n', '\r', ' ', '#', '/', ':', '<', '>', '?', '@', '[', '\\', ']', '^', '|':
		return true
	}
	return false
}

func isForbiddenDomain(c rune) bool {
	return isForbiddenHost(c) || c <= 0x1f || c == '%' || c == 0x7f
}

func parseOpaqueHost(input string) (string, bool) {
	if strings.ContainsFunc(input, isForbiddenHost) {
		return "", false
	}
	return percentEncodeString(input, c0ControlSet, nil), true
}

// idnaProfile is UTS #46 processing as domain to ASCII asks for it:
// CheckHyphens off, CheckBidi and CheckJoiners on, UseSTD3ASCIIRules
// off, nontransitional, and VerifyDnsLength off.
var idnaProfile = idna.New(
	idna.MapForLookup(),
	idna.BidiRule(),
	idna.CheckJoiners(true),
	idna.CheckHyphens(false),
	idna.StrictDomainName(false),
	idna.Transitional(false),
	idna.VerifyDNSLength(false),
)

// DomainToASCII is domain to ASCII of the URL Standard.
func DomainToASCII(domain string, beStrict bool) (string, bool) {
	ascii := true
	for i := 0; i < len(domain); i++ {
		if domain[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii && !beStrict {
		// ASCII is only lowercased, also labels of invalid Punycode.
		if domain == "" {
			return "", false
		}
		return strings.ToLower(domain), true
	}
	r, err := idnaProfile.ToASCII(domain)
	if err != nil || r == "" {
		return "", false
	}
	return r, true
}

// endsInNumber is the ends-in-a-number checker.
func endsInNumber(s string) bool {
	parts := strings.Split(s, ".")
	if parts[len(parts)-1] == "" {
		if len(parts) == 1 {
			return false
		}
		parts = parts[:len(parts)-1]
	}
	last := parts[len(parts)-1]
	if last != "" && strings.Trim(last, "0123456789") == "" {
		return true
	}
	_, ok := parseIPv4Number(last)
	return ok
}

// parseIPv4Number parses a part of an IPv4 address, decimal, octal or
// hexadecimal; the value may be large.
func parseIPv4Number(s string) (*big.Int, bool) {
	if s == "" {
		return nil, false
	}
	base := 10
	if len(s) >= 2 && (s[:2] == "0x" || s[:2] == "0X") {
		s, base = s[2:], 16
	} else if len(s) >= 2 && s[0] == '0' {
		s, base = s[1:], 8
	}
	if s == "" {
		return new(big.Int), true
	}
	for _, c := range s {
		switch base {
		case 10:
			if !isDigit(c) {
				return nil, false
			}
		case 8:
			if c < '0' || c > '7' {
				return nil, false
			}
		case 16:
			if !isHex(c) {
				return nil, false
			}
		}
	}
	v, ok := new(big.Int).SetString(s, base)
	return v, ok
}

// parseIPv4 is the IPv4 parser, for input that ends in a number.
func parseIPv4(s string) (uint32, bool) {
	parts := strings.Split(s, ".")
	if parts[len(parts)-1] == "" && len(parts) > 1 {
		parts = parts[:len(parts)-1]
	}
	if len(parts) > 4 {
		return 0, false
	}
	nums := make([]*big.Int, len(parts))
	for i, p := range parts {
		n, ok := parseIPv4Number(p)
		if !ok {
			return 0, false
		}
		nums[i] = n
	}
	for _, n := range nums[:len(nums)-1] {
		if n.Cmp(big.NewInt(255)) > 0 {
			return 0, false
		}
	}
	last := nums[len(nums)-1]
	limit := new(big.Int).Lsh(big.NewInt(1), uint(8*(5-len(nums))))
	if last.Cmp(limit) >= 0 {
		return 0, false
	}
	v := last.Uint64()
	for i, n := range nums[:len(nums)-1] {
		v += n.Uint64() << (8 * (3 - i))
	}
	return uint32(v), true
}

func serializeIPv4(v uint32) string {
	return strconv.Itoa(int(v>>24)) + "." + strconv.Itoa(int(v>>16&255)) + "." + strconv.Itoa(int(v>>8&255)) + "." + strconv.Itoa(int(v&255))
}

func hexVal(c rune) int {
	switch {
	case isDigit(c):
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	default:
		return int(c-'A') + 10
	}
}

// parseIPv6 is the IPv6 parser of the URL Standard.
func parseIPv6(in []rune) ([8]uint16, bool) {
	var a [8]uint16
	piece, compress := 0, -1
	p := 0
	at := func(i int) rune {
		if i < len(in) {
			return in[i]
		}
		return -1
	}
	if at(p) == ':' {
		if at(p+1) != ':' {
			return a, false
		}
		p += 2
		piece++
		compress = piece
	}
	for at(p) != -1 {
		if piece == 8 {
			return a, false
		}
		if at(p) == ':' {
			if compress >= 0 {
				return a, false
			}
			p++
			piece++
			compress = piece
			continue
		}
		value, length := 0, 0
		for length < 4 && at(p) != -1 && isHex(at(p)) {
			value = value*16 + hexVal(at(p))
			p++
			length++
		}
		if at(p) == '.' {
			if length == 0 {
				return a, false
			}
			p -= length
			if piece > 6 {
				return a, false
			}
			seen := 0
			for at(p) != -1 {
				v := -1
				if seen > 0 {
					if at(p) == '.' && seen < 4 {
						p++
					} else {
						return a, false
					}
				}
				if !isDigit(at(p)) {
					return a, false
				}
				for isDigit(at(p)) {
					n := int(at(p) - '0')
					if v == -1 {
						v = n
					} else if v == 0 {
						return a, false
					} else {
						v = v*10 + n
					}
					if v > 255 {
						return a, false
					}
					p++
				}
				a[piece] = a[piece]*0x100 + uint16(v)
				seen++
				if seen == 2 || seen == 4 {
					piece++
				}
			}
			if seen != 4 {
				return a, false
			}
			break
		} else if at(p) == ':' {
			p++
			if at(p) == -1 {
				return a, false
			}
		} else if at(p) != -1 {
			return a, false
		}
		a[piece] = uint16(value)
		piece++
	}
	if compress >= 0 {
		swaps := piece - compress
		piece = 7
		for piece != 0 && swaps > 0 {
			a[piece], a[compress+swaps-1] = a[compress+swaps-1], a[piece]
			piece--
			swaps--
		}
	} else if piece != 8 {
		return a, false
	}
	return a, true
}

func serializeIPv6(a [8]uint16) string {
	// The first longest run of two or more zero pieces is compressed.
	best, bestLen := -1, 1
	for i := 0; i < 8; {
		if a[i] != 0 {
			i++
			continue
		}
		j := i
		for j < 8 && a[j] == 0 {
			j++
		}
		if j-i > bestLen {
			best, bestLen = i, j-i
		}
		i = j
	}
	var b strings.Builder
	ignore0 := false
	for i := 0; i < 8; i++ {
		if ignore0 && a[i] == 0 {
			continue
		}
		ignore0 = false
		if i == best {
			if i == 0 {
				b.WriteString("::")
			} else {
				b.WriteByte(':')
			}
			ignore0 = true
			continue
		}
		b.WriteString(strconv.FormatUint(uint64(a[i]), 16))
		if i != 7 {
			b.WriteByte(':')
		}
	}
	return b.String()
}
