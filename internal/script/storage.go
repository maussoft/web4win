package script

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// store is a localStorage or sessionStorage.
type store struct {
	mu    sync.Mutex
	items map[string]string
	order []string // the keys in the order they were set
	size  int
	file  string      // where a localStorage is kept, or ""
	save  *time.Timer // to write it soon after a change
}

func (s *store) remove(k string) {
	for i, o := range s.order {
		if o == k {
			s.order = append(s.order[:i], s.order[i+1:]...)
			return
		}
	}
}

var (
	storesMu   sync.Mutex
	stores     = map[string]*store{}
	storageDir string
	writeMu    sync.Mutex // one write at a time
)

// SetStorageDir keeps localStorage in dir, a file for each origin, from
// one run of the browser to the next. Without it is kept in memory only.
func SetStorageDir(dir string) {
	storesMu.Lock()
	defer storesMu.Unlock()
	storageDir = dir
}

// StorageDir is where the browser keeps localStorage: in web4win in the
// cache directory of the user, next to the history.
func StorageDir() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "web4win", "storage")
}

// localStore returns the localStorage of an origin, which the tabs share
// while the browser runs.
func localStore(o string) *store {
	storesMu.Lock()
	defer storesMu.Unlock()
	s := stores[o]
	if s == nil {
		s = &store{items: map[string]string{}}
		if storageDir != "" && o != "null" {
			s.file = filepath.Join(storageDir, storageFile(o))
			s.load()
		}
		stores[o] = s
	}
	return s
}

// storageFile is the name of the file of an origin: its letters, digits,
// dots and hyphens, and the others as _ and their code in hex.
func storageFile(o string) string {
	var b strings.Builder
	for _, c := range []byte(o) {
		if 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '.' || c == '-' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "_%02x", c)
		}
	}
	return b.String() + ".json"
}

// load reads the file of the store: pairs of a key and its value.
func (s *store) load() {
	data, err := os.ReadFile(s.file)
	if err != nil {
		return
	}
	var pairs [][2]string
	if json.Unmarshal(data, &pairs) != nil {
		return
	}
	for _, kv := range pairs {
		if _, ok := s.items[kv[0]]; !ok {
			s.order = append(s.order, kv[0])
		}
		s.items[kv[0]] = kv[1]
	}
	for k, v := range s.items {
		s.size += len(k) + len(v)
	}
}

// changed writes the store a little later; s.mu is held.
func (s *store) changed() {
	if s.file == "" {
		return
	}
	if s.save == nil {
		s.save = time.AfterFunc(time.Second, s.write)
	} else {
		s.save.Reset(time.Second)
	}
}

// write writes the store to its file, or removes the file when the store
// is empty.
func (s *store) write() {
	writeMu.Lock()
	defer writeMu.Unlock()
	s.mu.Lock()
	pairs := make([][2]string, len(s.order))
	for i, k := range s.order {
		pairs[i] = [2]string{k, s.items[k]}
	}
	file := s.file
	s.mu.Unlock()
	if len(pairs) == 0 {
		os.Remove(file)
		return
	}
	data, _ := json.Marshal(pairs)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		slog.Info("storage", "err", err)
		return
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		slog.Info("storage", "err", err)
		return
	}
	if err := os.Rename(tmp, file); err != nil {
		slog.Info("storage", "err", err)
	}
}

// SaveStorage writes what changed in localStorage now, as the browser
// quits.
func SaveStorage() {
	storesMu.Lock()
	var due []*store
	for _, s := range stores {
		s.mu.Lock()
		if s.save != nil && s.save.Stop() {
			due = append(due, s)
		}
		s.mu.Unlock()
	}
	storesMu.Unlock()
	for _, s := range due {
		s.write()
	}
}
