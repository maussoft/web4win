package browser

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/maussoft/web4win/internal/fetch"
)

// DownloadsDir returns the folder that downloads are saved in.
func DownloadsDir() string {
	if d := downloadsFolder(); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return os.TempDir()
	}
	return filepath.Join(home, "Downloads")
}

// uniquePath returns dir/name, or "name (2).ext" and so on when that
// exists.
func uniquePath(dir, name string) string {
	p := filepath.Join(dir, name)
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 2; i < 1000; i++ {
		if _, err := os.Stat(p); os.IsNotExist(err) {
			if _, err := os.Stat(p + ".part"); os.IsNotExist(err) {
				return p
			}
		}
		p = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
	}
	return p
}

// Save writes a response to a new file in dir and closes it. progress is
// called now and then with the bytes so far and the total (-1 when
// unknown). The file is written as name.part and renamed when complete,
// and gets the mark of the web, so that Windows checks it before it runs.
func Save(ctx context.Context, r *fetch.Response, dir string, progress func(done, total int64)) (string, error) {
	defer r.Body.Close()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := uniquePath(dir, r.Filename())
	part := path + ".part"
	f, err := os.Create(part)
	if err != nil {
		return "", err
	}
	var done int64
	buf := make([]byte, 256<<10)
	last := time.Time{}
	for {
		if err := ctx.Err(); err != nil {
			f.Close()
			os.Remove(part)
			return "", err
		}
		n, rerr := r.Body.Read(buf)
		if n > 0 {
			if _, err := f.Write(buf[:n]); err != nil {
				f.Close()
				os.Remove(part)
				return "", err
			}
			done += int64(n)
			if progress != nil && time.Since(last) > 200*time.Millisecond {
				progress(done, r.Length)
				last = time.Now()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			os.Remove(part)
			return "", rerr
		}
	}
	if r.Length > 0 && done < r.Length {
		f.Close()
		os.Remove(part)
		return "", fmt.Errorf("the download stopped after %d of %d bytes", done, r.Length)
	}
	if err := f.Close(); err != nil {
		os.Remove(part)
		return "", err
	}
	if err := os.Rename(part, path); err != nil {
		return "", err
	}
	markOfTheWeb(path, r.URL)
	if progress != nil {
		progress(done, done)
	}
	return path, nil
}
