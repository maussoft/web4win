package engine

import (
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"strings"
)

// integritySep joins the URL of an image to the metadata of the
// integrity() modifier of its url(), in the key of the image: the
// same file is a different image with and without the check.
const integritySep = "\x00integrity:"

// withIntegrity returns the key of the image at u with the integrity
// metadata meta.
func withIntegrity(u, meta string) string {
	if u == "" || strings.TrimSpace(meta) == "" {
		return u
	}
	return u + integritySep + meta
}

// splitIntegrity splits the key of an image into its URL and integrity
// metadata.
func splitIntegrity(key string) (string, string) {
	u, meta, _ := strings.Cut(key, integritySep)
	return u, meta
}

// digests are the hashes of a response by the algorithms of Subresource
// Integrity, in base64.
type digests map[string]string

func digestsOf(data []byte) digests {
	s256 := sha256.Sum256(data)
	s384 := sha512.Sum384(data)
	s512 := sha512.Sum512(data)
	enc := base64.StdEncoding.EncodeToString
	return digests{"sha256": enc(s256[:]), "sha384": enc(s384[:]), "sha512": enc(s512[:])}
}

// integrityMatches tells whether a response with the digests d matches
// the integrity metadata meta: one of the hashes of the strongest
// algorithm in it is the response's. Metadata without a hash of a known
// algorithm matches anything. d is nil when the response is not known.
func integrityMatches(meta string, d digests) bool {
	strength := map[string]int{"sha256": 1, "sha384": 2, "sha512": 3}
	best := 0
	var hashes []string
	for _, item := range strings.Fields(meta) {
		alg, val, ok := strings.Cut(item, "-")
		if !ok || strength[alg] == 0 {
			continue
		}
		val, _, _ = strings.Cut(val, "?") // options
		switch s := strength[alg]; {
		case s > best:
			best, hashes = s, []string{alg + "-" + val}
		case s == best:
			hashes = append(hashes, alg+"-"+val)
		}
	}
	if best == 0 {
		return true
	}
	for _, h := range hashes {
		alg, val, _ := strings.Cut(h, "-")
		// base64url is allowed too.
		val = strings.NewReplacer("-", "+", "_", "/").Replace(val)
		if d != nil && d[alg] != "" && strings.TrimRight(d[alg], "=") == strings.TrimRight(val, "=") {
			return true
		}
	}
	return false
}
