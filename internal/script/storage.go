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
	"unicode/utf16"
	"unicode/utf8"

	"github.com/dop251/goja"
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
// while the browser runs. Pages in another partition, as the tests of the
// Web Platform Tests that run side by side, have their own, in memory.
func localStore(part, o string) *store {
	storesMu.Lock()
	defer storesMu.Unlock()
	key := o
	if part != "" {
		key = part + "\x00" + o
	}
	s := stores[key]
	if s == nil {
		s = &store{items: map[string]string{}}
		if storageDir != "" && o != "null" && part == "" {
			s.file = filepath.Join(storageDir, storageFile(o))
			s.load()
		}
		stores[key] = s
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

// storageQuota is how many bytes of keys and values a storage holds.
const storageQuota = 5 << 20

var (
	storagePagesMu sync.Mutex
	storagePages   = map[*Page]bool{} // that hear of changes to localStorage
)

// installStorage adds the native side of localStorage and sessionStorage:
// N.storage(local, url, op, key, value), where url is that of the
// document of the window, whose origin has the localStorage. A change
// to a localStorage is told to the other pages with N.storageBroadcast.
func (p *Page) installStorage(n *goja.Object) {
	vm := p.vm
	storagePagesMu.Lock()
	storagePages[p] = true
	storagePagesMu.Unlock()
	storage := func(local bool, u string) *store {
		if local {
			return localStore(p.storagePart, origin(u))
		}
		if p.session == nil {
			p.session = &store{items: map[string]string{}}
		}
		return p.session
	}
	n.Set("storage", func(c goja.FunctionCall) goja.Value {
		s := storage(c.Argument(0).ToBoolean(), c.Argument(1).String())
		op := c.Argument(2).String()
		s.mu.Lock()
		defer s.mu.Unlock()
		switch op {
		case "length":
			return vm.ToValue(len(s.order))
		case "key":
			i := c.Argument(3).ToInteger()
			if i >= 0 && i < int64(len(s.order)) {
				return wtf8Value(vm, s.order[i])
			}
			return goja.Null()
		case "keys":
			out := make([]any, len(s.order))
			for i, k := range s.order {
				out[i] = wtf8Value(vm, k)
			}
			return vm.NewArray(out...)
		case "get":
			if v, ok := s.items[wtf8(c.Argument(3))]; ok {
				return wtf8Value(vm, v)
			}
			return goja.Null()
		case "set":
			// [0] when the value is the same, [1, old value or null] when
			// it changed, [2] when the storage is full.
			k, v := wtf8(c.Argument(3)), wtf8(c.Argument(4))
			old, had := s.items[k]
			if had && old == v {
				return vm.NewArray(0)
			}
			size := s.size - len(old) + len(v)
			if !had {
				size += len(k)
			}
			if size > storageQuota {
				return vm.NewArray(2)
			}
			if had {
				s.size -= len(old)
			} else {
				s.size += len(k)
				s.order = append(s.order, k)
			}
			s.items[k] = v
			s.size += len(v)
			s.changed()
			if had {
				return vm.NewArray(1, wtf8Value(vm, old))
			}
			return vm.NewArray(1, goja.Null())
		case "remove":
			// The old value, or undefined when there was none.
			k := wtf8(c.Argument(3))
			old, ok := s.items[k]
			if !ok {
				return goja.Undefined()
			}
			s.size -= len(k) + len(old)
			delete(s.items, k)
			s.remove(k)
			s.changed()
			return wtf8Value(vm, old)
		case "clear":
			// Whether there was anything to clear.
			if len(s.order) == 0 {
				return vm.ToValue(false)
			}
			s.items, s.order, s.size = map[string]string{}, nil, 0
			s.changed()
			return vm.ToValue(true)
		}
		return goja.Undefined()
	})
	n.Set("storageOrigin", func(c goja.FunctionCall) goja.Value {
		return vm.ToValue(origin(c.Argument(0).String()))
	})
	n.Set("storageBroadcast", func(c goja.FunctionCall) goja.Value {
		o := origin(c.Argument(0).String())
		args := make([]goja.Value, 4)
		for i := range args {
			args[i] = c.Argument(i + 1)
		}
		// The values go to the other runtimes as Go strings, the lone
		// surrogates of a key or value as WTF-8.
		key, oldV, newV, src := wtf8Nullable(args[0]), wtf8Nullable(args[1]), wtf8Nullable(args[2]), args[3].String()
		part := p.storagePart
		storagePagesMu.Lock()
		var others []*Page
		for q := range storagePages {
			if q != p && q.storagePart == part {
				others = append(others, q)
			}
		}
		storagePagesMu.Unlock()
		for _, q := range others {
			q.host.Post(func() { q.storageEvent(o, key, oldV, newV, src) })
		}
		return goja.Undefined()
	})
}

// storageEvent fires the storage event of a change by another page to
// the localStorage of origin o at the windows of the page of that origin.
func (p *Page) storageEvent(o string, key, oldV, newV *string, src string) {
	if p.closed {
		return
	}
	fn, ok := goja.AssertFunction(p.vm.Get("__storageEvent"))
	if !ok {
		return
	}
	val := func(s *string) goja.Value {
		if s == nil {
			return goja.Null()
		}
		return wtf8Value(p.vm, *s)
	}
	p.run("storage event", func() error {
		_, err := fn(goja.Undefined(), p.vm.ToValue(o), val(key), val(oldV), val(newV), p.vm.ToValue(src))
		return err
	})
}

// forgetStorage stops telling p of changes to localStorage.
func forgetStorage(p *Page) {
	storagePagesMu.Lock()
	delete(storagePages, p)
	storagePagesMu.Unlock()
}

// wtf8 returns a string of JavaScript as WTF-8: UTF-8 that keeps lone
// surrogates, which storage keeps as they are.
func wtf8(v goja.Value) string {
	s, ok := v.ToString().(goja.String)
	if !ok {
		return v.String()
	}
	n := s.Length()
	units := make([]uint16, n)
	ascii := true
	for i := range n {
		units[i] = s.CharAt(i)
		if units[i] >= utf8.RuneSelf {
			ascii = false
		}
	}
	if ascii {
		return v.String()
	}
	b := make([]byte, 0, n*3)
	for i := 0; i < n; i++ {
		r := rune(units[i])
		if utf16.IsSurrogate(r) && r < 0xDC00 && i+1 < n && units[i+1] >= 0xDC00 && units[i+1] < 0xE000 {
			r = utf16.DecodeRune(r, rune(units[i+1]))
			i++
		}
		if utf16.IsSurrogate(r) {
			b = append(b, byte(0xE0|r>>12), byte(0x80|r>>6&0x3F), byte(0x80|r&0x3F))
		} else {
			b = utf8.AppendRune(b, r)
		}
	}
	return string(b)
}

func wtf8Nullable(v goja.Value) *string {
	if goja.IsNull(v) || goja.IsUndefined(v) {
		return nil
	}
	s := wtf8(v)
	return &s
}

// wtf8Value returns a string of JavaScript of WTF-8, see wtf8.
func wtf8Value(vm *goja.Runtime, s string) goja.Value {
	if utf8.ValidString(s) {
		return vm.ToValue(s)
	}
	var units []uint16
	for i := 0; i < len(s); {
		if c := s[i]; c == 0xED && i+2 < len(s) && s[i+1] >= 0xA0 {
			units = append(units, uint16(c&0x0F)<<12|uint16(s[i+1]&0x3F)<<6|uint16(s[i+2]&0x3F))
			i += 3
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		units = utf16.AppendRune(units, r)
		i += size
	}
	return goja.StringFromUTF16(units)
}
