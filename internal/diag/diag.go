// Package diag records what a program of the 4win series does, to find out
// what went wrong in it. It is off, and writes nothing, until bugs4win asks
// for it by setting a level: for all programs or for one, also while they
// run.
//
// This package is the same in every program of the series. Change it in all
// of them.
//
// Everything is in %LOCALAPPDATA%\bugs4win\diag and stays there, nothing is
// sent:
//
//	control.json                 what bugs4win asks of the programs
//	<app>\<run>.jsonl            the log of a run, one JSON object per line
//	<app>\<run>.crash.txt        fatal errors that recover cannot catch
//	snapshots\<id>\<app>-<pid>\  what a program was doing: when it crashed,
//	                             or when bugs4win asked
//
// With a level set, the last records of every level are also kept in memory,
// for a snapshot, and the commands and messages of the window are logged. At
// the level debug the Go flight recorder runs too.
//
// Never log passwords, keys or the contents of documents.
package diag

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/trace"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	maxLog       = 5 << 20            // a larger log is moved to .old
	maxRecent    = 1 << 20            // bytes of log records kept in memory
	maxStacks    = 8 << 20            // bytes of stack traces in a snapshot
	keepRuns     = 20                 // the runs of a program that are kept
	keepSnapshot = 7 * 24 * time.Hour // how long a snapshot is kept
)

// pollEvery is how often a program looks at control.json.
var pollEvery = 2 * time.Second

// Levels are the levels of SetLevel, from nothing to everything.
var Levels = []string{"off", "error", "warn", "info", "debug"}

const off = slog.Level(100) // above every level

func parseLevel(s string) slog.Level {
	switch s {
	case "debug":
		return slog.LevelDebug
	case "info":
		return slog.LevelInfo
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	}
	return off
}

// current is the session of this process, nil before Start.
var current atomic.Pointer[session]

type session struct {
	app, version string
	root         string
	started      time.Time
	level        slog.LevelVar // of the log file
	memory       slog.LevelVar // of the records in memory
	log          *logFile
	recent       *ring
	crash        string       // the crash file
	own          *slog.Logger // the log file and the memory
	also         *slog.Logger // the log of the program itself, or nil
	ui           *uiHook

	mu     sync.Mutex // one snapshot or change of the level at a time
	flight *trace.FlightRecorder

	stop chan struct{}
	done chan struct{}
}

// Dir returns the folder of the logs and snapshots.
func Dir() (string, error) {
	base, err := os.UserCacheDir() // %LOCALAPPDATA% on Windows
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "bugs4win", "diag"), nil
}

// Start makes the program listen to bugs4win. Call it on the thread of the
// window. It sets the default of log/slog, whose records also go to the
// handlers in also: the log that the program keeps itself. That cannot be
// the first default of log/slog, which would come back here.
func Start(app, version string, also ...slog.Handler) {
	if current.Load() != nil {
		return
	}
	root, err := Dir()
	if err != nil {
		return
	}
	current.Store(start(root, app, version, also...))
}

func start(root, app, version string, also ...slog.Handler) *session {
	now := time.Now()
	run := filepath.Join(root, app, fmt.Sprintf("%s-%d", now.UTC().Format("20060102-150405.000"), os.Getpid()))
	s := &session{
		app: app, version: version, root: root, started: now,
		log: &logFile{path: run + ".jsonl"}, recent: &ring{max: maxRecent}, crash: run + ".crash.txt",
		ui:   newUIHook(),
		stop: make(chan struct{}), done: make(chan struct{}),
	}
	s.level.Set(off)
	s.memory.Set(off)
	handlers := []slog.Handler{
		slog.NewJSONHandler(s.log, &slog.HandlerOptions{AddSource: true, Level: &s.level}),
		slog.NewJSONHandler(s.recent, &slog.HandlerOptions{AddSource: true, Level: &s.memory}),
	}
	s.own = slog.New(slog.NewMultiHandler(handlers...))
	if len(also) > 0 {
		s.also = slog.New(slog.NewMultiHandler(also...))
	}
	slog.SetDefault(slog.New(slog.NewMultiHandler(append(handlers, also...)...)))

	c := readControl(root)
	s.setLevel(parseLevel(c.level(app)))
	go s.watch(c.Snapshot)
	return s
}

// Crash logs a panic that was recovered, with a snapshot, when bugs4win asked
// for it. The log of the program itself always gets it. Call it first in the
// recover handler of main, with debug.Stack().
func Crash(recovered any, stack []byte) {
	s := current.Load()
	log := slog.Default()
	on := s != nil && s.level.Level() != off
	if s != nil && !on {
		if log = s.also; log == nil {
			return
		}
	}
	log.Error("crash", "panic", fmt.Sprint(recovered), "stack", string(stack))
	if on {
		s.snapshot("crash-"+time.Now().UTC().Format("20060102-150405.000"), "crash")
	}
}

// File logs an action on a file, such as "open". Call what it returns with
// the result when the action is done:
//
//	logged := diag.File("open", path)
//	data, err := os.ReadFile(path)
//	logged(err)
func File(action, path string) func(err error) {
	begin := time.Now()
	return func(err error) {
		ms := time.Since(begin).Milliseconds()
		if err != nil {
			slog.Error(action+" failed", "path", path, "ms", ms, "err", err)
			return
		}
		if !slog.Default().Enabled(context.Background(), slog.LevelInfo) {
			return
		}
		size := int64(-1)
		if i, err := os.Stat(path); err == nil {
			size = i.Size()
		}
		slog.Info(action, "path", path, "ms", ms, "bytes", size)
	}
}

// Exit ends the program like os.Exit, and notes that it ended normally.
func Exit(code int) {
	if s := current.Load(); s != nil {
		slog.Info("exit", "code", code)
		s.close()
	}
	os.Exit(code)
}

func (s *session) close() {
	close(s.stop)
	<-s.done
	s.setLevel(off)
}

// watch does what control.json asks. It has a goroutine of its own, so it
// also answers when the window hangs. Seen is the snapshot that was asked
// for before this program started.
func (s *session) watch(seen string) {
	defer close(s.done)
	tick := time.NewTicker(pollEvery)
	defer tick.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-tick.C:
		}
		c := readControl(s.root)
		s.setLevel(parseLevel(c.level(s.app)))
		if c.Snapshot != "" && c.Snapshot != seen {
			seen = c.Snapshot
			if err := s.snapshot(seen, "request"); err != nil {
				s.own.Warn("snapshot", "err", err)
			}
		}
	}
}

// setLevel switches to another level, with all that comes with it.
func (s *session) setLevel(level slog.Level) {
	s.mu.Lock()
	defer s.mu.Unlock()
	was := s.level.Level()
	if level == was {
		return
	}
	if was == off {
		dir := filepath.Dir(s.log.path)
		if os.MkdirAll(dir, 0o700) != nil {
			return // tried again at the next look
		}
		prune(dir)
		// A panic in another goroutine and errors such as a concurrent
		// map write end the program without passing a recover. This
		// takes over from a crash output of the program itself.
		if f, err := os.OpenFile(s.crash, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			debug.SetTraceback("all")
			debug.SetCrashOutput(f, debug.CrashOptions{})
			f.Close() // SetCrashOutput has its own handle
		}
		s.level.Set(slog.LevelInfo) // the log starts with what it is of
		s.memory.Set(slog.LevelDebug)
		s.own.Info("log", "app", s.app, "version", s.version, "commit", commit(), "started", s.started,
			"go", runtime.Version(), "arch", runtime.GOARCH, "pid", os.Getpid())
		s.ui.install()
	}
	s.level.Set(level)
	if debugging := level == slog.LevelDebug; debugging && s.flight == nil {
		fr := trace.NewFlightRecorder(trace.FlightRecorderConfig{MinAge: 30 * time.Second, MaxBytes: 16 << 20})
		if fr.Start() == nil {
			s.flight = fr
		}
	} else if !debugging && s.flight != nil {
		s.flight.Stop()
		s.flight = nil
	}
	if level == off {
		s.ui.remove()
		s.memory.Set(off)
		s.recent.Clear()
		s.log.Close()
		debug.SetCrashOutput(nil, debug.CrashOptions{})
		removeEmpty(s.crash)
	}
}

// info is info.json of a snapshot.
type info struct {
	App        string    `json:"app"`
	Version    string    `json:"version"`
	Commit     string    `json:"commit,omitempty"`
	Reason     string    `json:"reason"` // "crash" or "request"
	Time       time.Time `json:"time"`
	Started    time.Time `json:"started"`
	PID        int       `json:"pid"`
	Go         string    `json:"go"`
	Arch       string    `json:"arch"`
	Goroutines int       `json:"goroutines"`
	HeapBytes  uint64    `json:"heap_bytes"`
	Level      string    `json:"level"`
	Log        string    `json:"log"` // the log of this run
}

// snapshot writes what the program is doing. The folder gets its name when
// it is complete.
func (s *session) snapshot(id, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !validID(id) {
		return fmt.Errorf("diag: invalid snapshot %q", id)
	}
	dir := filepath.Join(s.root, "snapshots", id, fmt.Sprintf("%s-%d", s.app, os.Getpid()))
	tmp := dir + ".tmp"
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return err
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	data, err := json.MarshalIndent(info{
		App: s.app, Version: s.version, Commit: commit(), Reason: reason,
		Time: time.Now().UTC(), Started: s.started.UTC(), PID: os.Getpid(),
		Go: runtime.Version(), Arch: runtime.GOARCH,
		Goroutines: runtime.NumGoroutine(), HeapBytes: mem.HeapAlloc,
		Level: levelName(s.level.Level()), Log: s.log.path,
	}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tmp, "info.json"), data, 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tmp, "goroutines.txt"), stacks(), 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tmp, "recent.jsonl"), s.recent.Bytes(), 0o600); err != nil {
		return err
	}
	if s.flight != nil {
		if f, err := os.OpenFile(filepath.Join(tmp, "trace.out"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600); err == nil {
			s.flight.WriteTo(f) // the rest is worth having without it
			f.Close()
		}
	}
	return os.Rename(tmp, dir)
}

func levelName(l slog.Level) string {
	if l == off {
		return "off"
	}
	return strings.ToLower(l.String())
}

// stacks returns the stack traces of all goroutines.
func stacks() []byte {
	for size := 64 << 10; ; size *= 2 {
		buf := make([]byte, size)
		if n := runtime.Stack(buf, true); n < size || size >= maxStacks {
			return buf[:n]
		}
	}
}

func commit() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			if s.Key == "vcs.revision" {
				return s.Value
			}
		}
	}
	return ""
}

// logFile is a log that is made at the first record and is moved to .old when
// it gets too large.
type logFile struct {
	path string
	mu   sync.Mutex
	f    *os.File
	size int
}

func (l *logFile) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f != nil && l.size > 0 && l.size+len(p) > maxLog {
		l.f.Close()
		l.f, l.size = nil, 0
		os.Remove(l.path + ".old")
		os.Rename(l.path, l.path+".old")
	}
	if l.f == nil {
		f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return 0, err
		}
		l.f = f
	}
	n, err := l.f.Write(p)
	l.size += n
	return n, err
}

func (l *logFile) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return nil
	}
	err := l.f.Close()
	l.f = nil
	return err
}

// ring keeps the last log records. A handler of log/slog writes a record
// with one Write.
type ring struct {
	max   int
	mu    sync.Mutex
	lines [][]byte
	size  int
}

func (r *ring) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lines = append(r.lines, slices.Clone(p))
	r.size += len(p)
	for r.size > r.max && len(r.lines) > 1 {
		r.size -= len(r.lines[0])
		r.lines[0] = nil
		r.lines = r.lines[1:]
	}
	return len(p), nil
}

func (r *ring) Bytes() []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Concat(r.lines...)
}

func (r *ring) Clear() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lines, r.size = nil, 0
}

// prune deletes the files of all but the last runs in dir, and the empty
// crash files. Windows does not delete those of a program that is running.
func prune(dir string) {
	entries, err := os.ReadDir(dir) // sorted, so the oldest run first
	if err != nil {
		return
	}
	var runs []string
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		if run, ok := strings.CutSuffix(path, ".jsonl"); ok {
			runs = append(runs, run)
		}
		if strings.HasSuffix(path, ".crash.txt") {
			if i, err := e.Info(); err == nil && time.Since(i.ModTime()) > time.Minute {
				removeEmpty(path)
			}
		}
	}
	for len(runs) >= keepRuns {
		if os.Remove(runs[0]+".jsonl") == nil {
			os.Remove(runs[0] + ".jsonl.old")
			os.Remove(runs[0] + ".crash.txt")
		}
		runs = runs[1:]
	}
}

func removeEmpty(path string) {
	if i, err := os.Stat(path); err == nil && i.Size() == 0 {
		os.Remove(path)
	}
}

// control is control.json, for example:
//
//	{"level": "warn", "levels": {"note4win": "debug"}}
type control struct {
	Level    string            `json:"level,omitempty"`    // of all programs
	Levels   map[string]string `json:"levels,omitempty"`   // of one program, above that
	Snapshot string            `json:"snapshot,omitempty"` // the last one that was asked for
}

func (c control) level(app string) string {
	level := c.Level
	if l, ok := c.Levels[app]; ok {
		level = l
	}
	if !slices.Contains(Levels, level) {
		return "off"
	}
	return level
}

func readControl(root string) control {
	var c control
	if data, err := os.ReadFile(filepath.Join(root, "control.json")); err == nil {
		if json.Unmarshal(data, &c) != nil {
			return control{}
		}
	}
	return c
}

func writeControl(root string, c control) error {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(root, "control.json")
	tmp := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	// Windows refuses to replace the file while a program reads it.
	for range 50 {
		if err = os.Rename(tmp, path); err == nil {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	os.Remove(tmp)
	return err
}

// Level returns the level of a program, or of all programs when app is "".
func Level(app string) string {
	root, err := Dir()
	if err != nil {
		return "off"
	}
	return readControl(root).level(app)
}

// SetLevel sets the level of a program, or of all programs when app is "".
// Programs that are running follow within seconds.
func SetLevel(app, level string) error {
	if !slices.Contains(Levels, level) {
		return fmt.Errorf("diag: unknown level %q", level)
	}
	root, err := Dir()
	if err != nil {
		return err
	}
	c := readControl(root)
	if app == "" {
		c.Level, c.Levels = level, nil
	} else {
		if c.Levels == nil {
			c.Levels = map[string]string{}
		}
		c.Levels[app] = level
	}
	return writeControl(root, c)
}

// RequestSnapshot asks all running programs of the series for a snapshot
// and returns the folder where they come. A program that is complete has a
// folder without .tmp in it; ctx tells how long to wait for the first.
func RequestSnapshot(ctx context.Context) (string, error) {
	root, err := Dir()
	if err != nil {
		return "", err
	}
	snapshots := filepath.Join(root, "snapshots")
	if entries, err := os.ReadDir(snapshots); err == nil {
		for _, e := range entries {
			if i, err := e.Info(); err == nil && e.IsDir() && validID(e.Name()) && time.Since(i.ModTime()) > keepSnapshot {
				os.RemoveAll(filepath.Join(snapshots, e.Name()))
			}
		}
	}
	c := readControl(root)
	c.Snapshot = time.Now().UTC().Format("20060102-150405.000")
	dir := filepath.Join(snapshots, c.Snapshot)
	if err := writeControl(root, c); err != nil {
		return "", err
	}
	for {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".tmp") {
				return dir, nil
			}
		}
		select {
		case <-ctx.Done():
			return dir, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// validID accepts what RequestSnapshot and Crash make, which is also what
// keeps the name of a snapshot inside its folder.
func validID(id string) bool {
	if id == "" || len(id) > 64 || strings.Contains(id, "..") {
		return false
	}
	for _, r := range id {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '.' {
			return false
		}
	}
	return true
}
