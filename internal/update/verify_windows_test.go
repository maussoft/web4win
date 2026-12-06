//go:build windows

package update

import (
	"os"
	"testing"
)

// TestVerifySigned checks the Authenticode check against a signed release
// file, named by WEB4WIN_SIGNED (for example dist/web4win-x.y.z-amd64.msi),
// and against an unsigned file.
func TestVerifySigned(t *testing.T) {
	p := os.Getenv("WEB4WIN_SIGNED")
	if p == "" {
		t.Skip("WEB4WIN_SIGNED is not set")
	}
	if err := verifySignature(p); err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	unsigned := t.TempDir() + `\unsigned.exe`
	os.WriteFile(unsigned, []byte("MZ"), 0o644)
	if err := verifySignature(unsigned); err == nil {
		t.Fatal("an unsigned file passed")
	}
}
