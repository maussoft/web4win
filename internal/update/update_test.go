package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"0.1.3", "0.1.2", true},
		{"0.2.0", "0.1.9", true},
		{"0.1.10", "0.1.9", true},
		{"1.0.0", "0.9.9", true},
		{"0.1.2", "0.1.2", false},
		{"0.1.1", "0.1.2", false},
		{"0.1.3", "dev", false},
		{"x", "0.1.2", false},
		{"0.1", "0.0.1", false},
	} {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestSumOf(t *testing.T) {
	h := hex.EncodeToString(make([]byte, 32))
	sums := h + "  web4win-0.2.0-amd64.msi\n" + "zz  web4win-0.2.0-arm64.exe\n" + h + " *web4win-0.2.0-amd64.exe\n"
	if s, ok := SumOf(sums, "web4win-0.2.0-amd64.msi"); !ok || s != h {
		t.Fatal("msi")
	}
	if _, ok := SumOf(sums, "web4win-0.2.0-arm64.exe"); ok {
		t.Fatal("a bad hash was accepted")
	}
	if _, ok := SumOf(sums, "web4win-0.2.0-amd64.exe"); !ok {
		t.Fatal("binary mode line")
	}
	if _, ok := SumOf(sums, "nope"); ok {
		t.Fatal("missing name")
	}
}

// release serves a fake GitHub release of version v with one asset.
func release(t *testing.T, v, asset string, content []byte, badSum bool) {
	sum := sha256.Sum256(content)
	hexSum := hex.EncodeToString(sum[:])
	if badSum {
		hexSum = hex.EncodeToString(make([]byte, 32))
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/releases/tag/v"+v, http.StatusFound)
	})
	mux.HandleFunc("/releases/tag/", func(w http.ResponseWriter, r *http.Request) {
		t.Error("the release page was loaded")
	})
	mux.HandleFunc("/releases/download/v"+v+"/SHA256SUMS", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  %s\n", hexSum, asset)
	})
	mux.HandleFunc("/releases/download/v"+v+"/"+asset, func(w http.ResponseWriter, r *http.Request) {
		w.Write(content)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	old := Releases
	Releases = srv.URL + "/releases"
	t.Cleanup(func() { Releases = old })
}

func portable(t *testing.T, version string) *Updater {
	dir := t.TempDir()
	exe := filepath.Join(dir, "web4win.exe")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	return &Updater{Version: version, Exe: exe, Dir: filepath.Join(dir, "update"), Arch: "amd64",
		Verify: func(string) error { return nil }}
}

func TestUpToDate(t *testing.T) {
	release(t, "0.1.2", "web4win-0.1.2-amd64.exe", []byte("new"), false)
	u := portable(t, "0.1.2")
	p, err := u.Check(context.Background())
	if err != nil || p != nil {
		t.Fatalf("%v %v", p, err)
	}
}

func TestPortableUpdate(t *testing.T) {
	release(t, "0.2.0", "web4win-0.2.0-amd64.exe", []byte("new"), false)
	u := portable(t, "0.1.2")
	p, err := u.Check(context.Background())
	if err != nil || p == nil || p.Version != "0.2.0" {
		t.Fatalf("%v %v", p, err)
	}
	if err := u.Apply(p); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(u.Exe); string(b) != "new" {
		t.Fatalf("exe is %q", b)
	}
	if b, _ := os.ReadFile(u.Exe + ".old"); string(b) != "old" {
		t.Fatalf("old exe is %q", b)
	}
	u.Cleanup()
	if _, err := os.Stat(u.Exe + ".old"); !os.IsNotExist(err) {
		t.Fatal("the old exe was not removed")
	}
	if _, err := os.Stat(filepath.Join(u.Dir, "lock")); !os.IsNotExist(err) {
		t.Fatal("the lock was left")
	}
}

func TestInstalledAsset(t *testing.T) {
	release(t, "0.2.0", "web4win-0.2.0-amd64.msi", []byte("msi"), false)
	u := portable(t, "0.1.2")
	u.Installed = true
	p, err := u.Check(context.Background())
	if err != nil || p == nil || filepath.Base(p.Path) != "web4win-0.2.0-amd64.msi" {
		t.Fatalf("%v %v", p, err)
	}
	// Apply leaves an installed exe alone: the MSI is installed at exit.
	if err := u.Apply(p); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(u.Exe); string(b) != "old" {
		t.Fatalf("exe is %q", b)
	}
}

func TestBadSum(t *testing.T) {
	release(t, "0.2.0", "web4win-0.2.0-amd64.exe", []byte("tampered"), true)
	u := portable(t, "0.1.2")
	if p, err := u.Check(context.Background()); err == nil || p != nil {
		t.Fatalf("a file with the wrong SHA-256 was accepted: %v", p)
	}
	if entries, _ := os.ReadDir(u.Dir); len(entries) != 0 {
		t.Fatalf("left behind: %v", entries)
	}
}

func TestBadSignature(t *testing.T) {
	release(t, "0.2.0", "web4win-0.2.0-amd64.exe", []byte("new"), false)
	u := portable(t, "0.1.2")
	u.Verify = func(string) error { return errors.New("not signed") }
	if p, err := u.Check(context.Background()); err == nil || p != nil {
		t.Fatalf("an unsigned file was accepted: %v", p)
	}
	if _, err := os.Stat(filepath.Join(u.Dir, "web4win-0.2.0-amd64.exe")); !os.IsNotExist(err) {
		t.Fatal("the unsigned file was kept")
	}
}

func TestLocked(t *testing.T) {
	release(t, "0.2.0", "web4win-0.2.0-amd64.exe", []byte("new"), false)
	u := portable(t, "0.1.2")
	os.MkdirAll(u.Dir, 0o755)
	os.WriteFile(filepath.Join(u.Dir, "lock"), nil, 0o644)
	// Another process is downloading: this one leaves it, and says so.
	if p, err := u.Check(context.Background()); !errors.Is(err, ErrBusy) || p != nil {
		t.Fatalf("%v %v", p, err)
	}
}

func TestEnabled(t *testing.T) {
	if (&Updater{Version: "dev", Arch: "amd64"}).Enabled() {
		t.Fatal("dev build")
	}
	if !(&Updater{Version: "0.1.2", Arch: "arm64"}).Enabled() {
		t.Fatal("release build")
	}
}
