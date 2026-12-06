// Package update keeps web4win evergreen: it looks for a newer release on
// GitHub, downloads it, checks it and puts it in place.
//
// A portable exe replaces itself right away (Windows lets a running exe be
// renamed), so the next start runs the new version. An installed web4win
// downloads the MSI and installs it silently when the last web4win window
// closes. A download is only used when its SHA-256 is the one in the
// release's SHA256SUMS and it is signed by Maussoft B.V. (on Windows, with
// Authenticode).
package update

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/maussoft/web4win/internal/fetch"
)

// Releases is the GitHub releases page of web4win.
var Releases = "https://github.com/maussoft/web4win/releases"

// Updater finds, downloads and applies updates.
type Updater struct {
	Version   string // the running version, "major.minor.build"
	Exe       string // the running exe
	Dir       string // where downloads are kept
	Installed bool   // installed with the MSI, rather than a portable exe
	Arch      string // GOARCH

	// Verify checks the signature of a downloaded file. New sets it to
	// the Authenticode check on Windows.
	Verify func(path string) error

	hc *http.Client
}

// ErrBusy means that another web4win process is downloading the update.
var ErrBusy = errors.New("another web4win window is downloading the update")

// Pending is a downloaded and checked update.
type Pending struct {
	Version string
	Path    string
}

// New returns an updater for the running exe.
func New(version string) (*Updater, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	cache, err := os.UserCacheDir() // %LOCALAPPDATA% on Windows
	if err != nil {
		return nil, err
	}
	u := &Updater{
		Version: version,
		Exe:     exe,
		Dir:     filepath.Join(cache, "web4win", "update"),
		Arch:    runtime.GOARCH,
		Verify:  verifySignature,
	}
	// The MSI installs into %LOCALAPPDATA%\Programs\web4win, and only for
	// amd64.
	installDir := filepath.Join(cache, "Programs", "web4win")
	u.Installed = u.Arch == "amd64" && strings.EqualFold(filepath.Dir(exe), installDir)
	return u, nil
}

// Enabled tells whether this build updates itself: not a development
// build, and not on an architecture without releases.
func (u *Updater) Enabled() bool {
	_, ok := parseVersion(u.Version)
	return ok && (u.Arch == "amd64" || u.Arch == "arm64")
}

func (u *Updater) client() *http.Client {
	if u.hc == nil {
		u.hc = &http.Client{
			Timeout: 30 * time.Minute,
			Transport: &http.Transport{
				Proxy:                 http.ProxyFromEnvironment,
				TLSHandshakeTimeout:   15 * time.Second,
				ResponseHeaderTimeout: 30 * time.Second,
			},
		}
	}
	return u.hc
}

func (u *Updater) get(ctx context.Context, url string, follow bool) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", fetch.UserAgent)
	c := *u.client()
	if !follow {
		c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	return c.Do(req)
}

// Latest returns the version of the latest release. GitHub redirects
// releases/latest to releases/tag/v<version>.
func (u *Updater) Latest(ctx context.Context) (string, error) {
	resp, err := u.get(ctx, Releases+"/latest", false)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	if resp.StatusCode/100 != 3 || loc == "" {
		return "", fmt.Errorf("latest release: unexpected status %s", resp.Status)
	}
	tag := path.Base(loc)
	v := strings.TrimPrefix(tag, "v")
	if _, ok := parseVersion(v); !ok || !strings.HasPrefix(tag, "v") {
		return "", fmt.Errorf("latest release: unexpected tag %q", tag)
	}
	return v, nil
}

// Asset returns the file name of the release download for this install.
func (u *Updater) Asset(version string) string {
	if u.Installed {
		return "web4win-" + version + "-amd64.msi"
	}
	return "web4win-" + version + "-" + u.Arch + ".exe"
}

// Check looks for a newer release and downloads and checks it. It returns
// nil without an error when web4win is up to date. Only one process
// downloads at a time; the others return ErrBusy.
func (u *Updater) Check(ctx context.Context) (*Pending, error) {
	latest, err := u.Latest(ctx)
	if err != nil {
		return nil, err
	}
	if !Newer(latest, u.Version) {
		u.clean("")
		return nil, nil
	}
	if err := os.MkdirAll(u.Dir, 0o755); err != nil {
		return nil, err
	}
	unlock, ok := u.lock()
	if !ok {
		return nil, ErrBusy
	}
	defer unlock()

	name := u.Asset(latest)
	base := Releases + "/download/v" + latest + "/"
	sums, err := u.download(ctx, base+"SHA256SUMS", 1<<16)
	if err != nil {
		return nil, err
	}
	want, ok := SumOf(string(sums), name)
	if !ok {
		return nil, fmt.Errorf("%s is not in SHA256SUMS", name)
	}
	u.clean(name)
	dst := filepath.Join(u.Dir, name)
	if sum, err := fileSum(dst); err != nil || sum != want {
		if err := u.downloadFile(ctx, base+name, dst, want); err != nil {
			return nil, err
		}
	}
	if err := u.Verify(dst); err != nil {
		os.Remove(dst)
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return &Pending{Version: latest, Path: dst}, nil
}

// lock makes a lock file, so that two web4win processes do not download
// at the same time. A lock older than an hour is left over from a process
// that stopped, and is taken over.
func (u *Updater) lock() (func(), bool) {
	p := filepath.Join(u.Dir, "lock")
	for range 2 {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			f.Close()
			return func() { os.Remove(p) }, true
		}
		if fi, err := os.Stat(p); err == nil && time.Since(fi.ModTime()) > time.Hour {
			os.Remove(p)
			continue
		}
		break
	}
	return nil, false
}

// clean removes the downloads other than keep.
func (u *Updater) clean(keep string) {
	entries, _ := os.ReadDir(u.Dir)
	for _, e := range entries {
		if n := e.Name(); n != keep && n != "lock" && strings.HasPrefix(n, "web4win-") {
			os.Remove(filepath.Join(u.Dir, n))
		}
	}
}

func (u *Updater) download(ctx context.Context, url string, limit int64) ([]byte, error) {
	resp, err := u.get(ctx, url, true)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s: too large", url)
	}
	return data, nil
}

// downloadFile downloads url to dst, through dst.part, and checks that its
// SHA-256 is want.
func (u *Updater) downloadFile(ctx context.Context, url, dst, want string) error {
	resp, err := u.get(ctx, url, true)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", url, resp.Status)
	}
	part := dst + ".part"
	f, err := os.Create(part)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, 256<<20))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && hex.EncodeToString(h.Sum(nil)) != want {
		err = errors.New(path.Base(url) + ": the SHA-256 does not match SHA256SUMS")
	}
	if err != nil {
		os.Remove(part)
		return err
	}
	return os.Rename(part, dst)
}

func fileSum(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// SumOf returns the SHA-256 of name in the text of a SHA256SUMS file
// (lines of "<hex>  <name>", as sha256sum writes them).
func SumOf(sums, name string) (string, bool) {
	sc := bufio.NewScanner(strings.NewReader(sums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name && len(f[0]) == 64 {
			if _, err := hex.DecodeString(f[0]); err == nil {
				return strings.ToLower(f[0]), true
			}
		}
	}
	return "", false
}

// Apply puts a portable update in place: the running exe is renamed to
// .old (Windows allows that) and the new one takes its name. The next
// start runs the new version and removes the .old file. An installed
// web4win is updated by InstallOnExit instead.
func (u *Updater) Apply(p *Pending) error {
	if u.Installed {
		return nil
	}
	old := u.Exe + ".old"
	os.Remove(old)
	if err := os.Rename(u.Exe, old); err != nil {
		return err
	}
	if err := copyFile(p.Path, u.Exe); err != nil {
		os.Remove(u.Exe)
		os.Rename(old, u.Exe)
		return err
	}
	os.Remove(p.Path)
	return nil
}

// Cleanup removes what an earlier update left behind: the exe that was
// replaced. It is called at start.
func (u *Updater) Cleanup() {
	if !u.Installed {
		os.Remove(u.Exe + ".old")
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// Newer tells whether version a is newer than version b. A version that
// does not parse is never newer.
func Newer(a, b string) bool {
	va, ok := parseVersion(a)
	if !ok {
		return false
	}
	vb, ok := parseVersion(b)
	if !ok {
		return false
	}
	for i := range va {
		if va[i] != vb[i] {
			return va[i] > vb[i]
		}
	}
	return false
}

func parseVersion(v string) ([3]int, bool) {
	var out [3]int
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}
