package browser

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// MaxHistory is the number of pages the history keeps.
const MaxHistory = 500

// Visit is a page in the history of the address bar.
type Visit struct {
	URL   string    `json:"url"`
	Title string    `json:"title,omitempty"`
	Time  time.Time `json:"time"`
}

// History is the list of pages that were visited or typed in the address
// bar, most recent first. It is kept in a file that all web4win windows
// share: a save merges what other windows saved in the meantime.
type History struct {
	path string

	mu      sync.Mutex
	visits  []Visit
	pending []Visit              // added here since the file was last read
	removed map[string]time.Time // key -> when it was removed here
	session map[string]bool      // the keys of what was visited here, never saved
	keys    map[string]bool      // the keys of visits, nil when they changed, see Visited
	modTime time.Time            // of the file when it was last read
	saveMu  sync.Mutex
}

// HistoryPath is the file of the history: %LOCALAPPDATA%\web4win on
// Windows, next to the updates.
func HistoryPath() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "web4win", "history.json")
}

// OpenHistory reads the history in path. A missing or broken file gives an
// empty history; path "" keeps it in memory only.
func OpenHistory(path string) *History {
	h := &History{path: path, removed: map[string]time.Time{}}
	h.mu.Lock()
	h.reload()
	h.mu.Unlock()
	return h
}

// historyKey is what makes two URLs the same page: the case of the scheme
// and host and an empty path do not count.
func historyKey(u string) string {
	i := strings.Index(u, "://")
	if i < 0 {
		return u
	}
	rest := u[i+3:]
	end := strings.IndexAny(rest, "/?#")
	if end < 0 {
		end = len(rest)
	}
	host, tail := rest[:end], rest[end:]
	if tail == "/" {
		tail = ""
	}
	return strings.ToLower(u[:i+3]+host) + tail
}

// remembered says whether a URL belongs in the history: pages from the
// web and files, not internal or huge data URLs.
func remembered(u string) bool {
	l := strings.ToLower(u)
	if len(u) > 2048 {
		return false
	}
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "file:")
}

func readVisits(path string) ([]Visit, time.Time) {
	if path == "" {
		return nil, time.Time{}
	}
	fi, err := os.Stat(path)
	if err != nil {
		return nil, time.Time{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, time.Time{}
	}
	var v []Visit
	if json.Unmarshal(data, &v) != nil {
		return nil, fi.ModTime()
	}
	return v, fi.ModTime()
}

// merge combines two lists: the latest visit of each page counts, and
// what was removed here stays removed. The result is sorted, most recent
// first, and capped.
func merge(a, b []Visit, removed map[string]time.Time) []Visit {
	byKey := map[string]int{}
	var out []Visit
	for _, list := range [][]Visit{a, b} {
		for _, v := range list {
			if !remembered(v.URL) {
				continue
			}
			k := historyKey(v.URL)
			if t, ok := removed[k]; ok && !v.Time.After(t) {
				continue
			}
			i, ok := byKey[k]
			if !ok {
				byKey[k] = len(out)
				out = append(out, v)
				continue
			}
			old := out[i]
			if v.Time.After(old.Time) {
				if v.Title == "" {
					v.Title = old.Title
				}
				out[i] = v
			} else if old.Title == "" {
				out[i].Title = v.Title
			}
		}
	}
	slices.SortStableFunc(out, func(x, y Visit) int { return y.Time.Compare(x.Time) })
	if len(out) > MaxHistory {
		out = out[:MaxHistory]
	}
	return out
}

// reload merges the file into the list when another window changed it.
func (h *History) reload() {
	if h.path == "" {
		return
	}
	fi, err := os.Stat(h.path)
	if err != nil || fi.ModTime().Equal(h.modTime) {
		return
	}
	// The file has the pages of all windows, without those another window
	// removed; what was added here since it was last read is not in it yet.
	disk, mt := readVisits(h.path)
	h.visits, h.keys = merge(h.pending, disk, h.removed), nil
	h.modTime = mt
}

// Add puts a page at the top of the history, or moves it there. An empty
// title keeps the title it had. It returns false for pages that the history
// does not keep, such as about:home.
func (h *History) Add(u, title string) bool {
	if !remembered(u) {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	k := historyKey(u)
	now := time.Now()
	if len(h.visits) > 0 && !now.After(h.visits[0].Time) {
		now = h.visits[0].Time.Add(time.Nanosecond) // keep the order
	}
	v := Visit{URL: u, Title: strings.TrimSpace(title), Time: now}
	for i, old := range h.visits {
		if historyKey(old.URL) == k {
			if v.Title == "" {
				v.Title = old.Title
			}
			h.visits = slices.Delete(h.visits, i, i+1)
			break
		}
	}
	h.visits, h.keys = slices.Insert(h.visits, 0, v), nil
	if len(h.visits) > MaxHistory {
		h.visits = h.visits[:MaxHistory]
	}
	if h.path != "" && len(h.pending) < MaxHistory {
		h.pending = append(h.pending, v)
	}
	return true
}

// Visit remembers a page as visited for as long as the program runs,
// without a place in the list or the file: also the places within a page
// that links went to, and the pages that the list has no more room for.
func (h *History) Visit(u string) {
	if !remembered(u) {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.session == nil {
		h.session = map[string]bool{}
	}
	h.session[historyKey(u)] = true
}

// Visited tells whether a page is in the history, for the colour of links
// to it. It is asked for all links of a page, so it does not look whether
// another window changed the file.
func (h *History) Visited(u string) bool {
	k := historyKey(u)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.keys == nil {
		h.keys = make(map[string]bool, len(h.visits))
		for _, v := range h.visits {
			h.keys[historyKey(v.URL)] = true
		}
	}
	return h.keys[k] || h.session[k]
}

// Remove takes a page out of the history.
func (h *History) Remove(u string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	k := historyKey(u)
	// Removed after the last visit, even when the clock went back.
	t := time.Now()
	for _, v := range h.visits {
		if historyKey(v.URL) == k && v.Time.After(t) {
			t = v.Time
		}
	}
	h.removed[k] = t
	h.keys = nil
	delete(h.session, k)
	h.visits = slices.DeleteFunc(h.visits, func(v Visit) bool { return historyKey(v.URL) == k })
	h.pending = slices.DeleteFunc(h.pending, func(v Visit) bool { return historyKey(v.URL) == k })
}

// Recent returns the n most recent pages.
func (h *History) Recent(n int) []Visit {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.reload()
	return slices.Clone(h.visits[:min(n, len(h.visits))])
}

// noScheme drops the scheme of a URL, as people type it.
func noScheme(u string) string {
	if i := strings.Index(u, "://"); i >= 0 && i < 10 {
		return u[i+3:]
	}
	return strings.TrimPrefix(u, "file:")
}

// Match returns up to n pages that match what was typed: first the URLs
// that start with it (without the scheme and "www."), then the titles with
// a word that starts with it, then the URLs and titles that contain it;
// more recent first within each.
func (h *History) Match(text string, n int) []Visit {
	q := strings.ToLower(strings.TrimSpace(text))
	if q == "" || n <= 0 {
		return nil
	}
	h.mu.Lock()
	h.reload()
	visits := slices.Clone(h.visits)
	h.mu.Unlock()
	terms := strings.Fields(q)
	// Typed without "www.", a URL matches with or without it.
	bareQ := noScheme(q)
	www := strings.HasPrefix(bareQ, "www.")
	type hit struct {
		rank, i int
	}
	var hits []hit
	for i, v := range visits {
		u := strings.ToLower(v.URL)
		title := strings.ToLower(v.Title)
		rank := -1
		switch {
		case strings.HasPrefix(u, q):
			rank = 0
		case strings.HasPrefix(noScheme(u), bareQ) || !www && strings.HasPrefix(strings.TrimPrefix(noScheme(u), "www."), bareQ):
			rank = 0
		case wordPrefix(title, q):
			rank = 1
		default:
			all := true
			for _, t := range terms {
				if !strings.Contains(u, t) && !strings.Contains(title, t) {
					all = false
					break
				}
			}
			if all {
				rank = 2
			}
		}
		if rank >= 0 {
			hits = append(hits, hit{rank, i})
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return a.rank - b.rank })
	out := make([]Visit, 0, min(n, len(hits)))
	for _, x := range hits[:min(n, len(hits))] {
		out = append(out, visits[x.i])
	}
	return out
}

// wordPrefix says whether a word of s starts with q.
func wordPrefix(s, q string) bool {
	for i := 0; ; {
		j := strings.Index(s[i:], q)
		if j < 0 {
			return false
		}
		j += i
		if j == 0 || !isWordByte(s[j-1]) {
			return true
		}
		i = j + 1
	}
}

func isWordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c >= 0x80
}

// Save writes the history to its file, merged with what other windows
// wrote since it was read.
func (h *History) Save() error {
	if h.path == "" {
		return nil
	}
	h.saveMu.Lock()
	defer h.saveMu.Unlock()
	disk, _ := readVisits(h.path)
	h.mu.Lock()
	h.visits, h.keys = merge(h.pending, disk, h.removed), nil
	h.pending = nil
	data, err := json.MarshalIndent(h.visits, "", "\t")
	h.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(h.path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(h.path), "history-*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	// Another window may be reading the file just now.
	for try := 0; err == nil; try++ {
		if err = os.Rename(tmp.Name(), h.path); err == nil || try == 4 {
			break
		}
		err = nil
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if fi, err := os.Stat(h.path); err == nil {
		h.mu.Lock()
		h.modTime = fi.ModTime()
		h.mu.Unlock()
	}
	return nil
}
